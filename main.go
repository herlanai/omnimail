package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/herlanai/omnigo"
	"github.com/herlanai/omnigo/omniweb"
	brand "github.com/herlanai/omnimail/assets"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcli"
	"github.com/herlanai/omnimail/internal/notify"
	"github.com/herlanai/omnimail/internal/service"
)

// Embedding the directory (including its tracked marker) also allows building
// the development RPC host before the first frontend build.
//
//go:embed all:dist/client*
var client embed.FS

type bindings struct {
	web      *omniweb.Router
	events   *omniweb.Events
	streams  *omniweb.Streams
	outbox   *outbox
	publish  func(service.MailUpdate) (omniweb.EventDelivery, error)
	outgoing func(outgoingUpdate) (omniweb.EventDelivery, error)
	desktop  []omnigo.Registration
}

type outgoingUpdate struct {
	Email  string `json:"email"`
	Folder string `json:"folder"`
}

func bind[I, O any](b *bindings, name string, fn func(context.Context, I) O) {
	handler := func(ctx context.Context, r I) (O, error) { return fn(ctx, r), nil }
	if err := omniweb.Bind(b.web, name, "", handler); err != nil {
		panic(err)
	}
	b.desktop = append(b.desktop, omnigo.Method(name, handler))
}

type ReaderRequest struct {
	Query   service.MailQuery `json:"query"`
	English bool              `json:"english"`
	Plain   bool              `json:"plain,omitempty"`
	Reflow  bool              `json:"reflow,omitempty"`
	Summary string            `json:"summary,omitempty"`
}

func register(ctx context.Context, s *service.Service) *bindings {
	b := &bindings{
		web:     omniweb.NewRouter(0, 0),
		events:  omniweb.NewEvents(),
		streams: omniweb.NewStreams(0),
		outbox:  newOutbox(ctx, s.Send),
	}
	publish, err := omniweb.RegisterEvent[service.MailUpdate](b.events, "mail.updated", "")
	if err != nil {
		panic(err)
	}
	b.publish = publish
	b.outgoing, err = omniweb.RegisterEvent[outgoingUpdate](b.events, "mail.outgoing", "")
	if err != nil {
		panic(err)
	}
	bind(b, "app.state", s.State)
	bind(b, "app.preferences", s.Preferences)
	bind(b, "calendar.list", s.ListEvents)
	bind(b, "calendar.save", s.SaveEvent)
	bind(b, "calendar.delete", s.DeleteEvent)
	bind(b, "contact.list", s.ListContacts)
	bind(b, "contact.update", s.Contact)
	bind(b, "account.connect", s.Connect)
	bind(b, "account.test", s.TestAccount)
	bind(b, "account.remove", s.Disconnect)
	bind(b, "model.configure", s.Configure)
	bind(b, "mail.list", s.List)
	bind(b, "mail.read", s.Read)
	bind(b, "mail.image", s.ReaderImage)
	bind(b, "mail.summarySources", s.SummarySources)
	bind(b, "mail.saveSummary", s.SaveSummary)
	var desktop *omnigo.Application
	b.desktop = append(b.desktop, func(app *omnigo.Application) error {
		desktop = app
		return nil
	})
	bind(b, "mail.openLink", func(ctx context.Context, r LinkInput) service.Status {
		// A web preview opens links in its own browser, never on the host.
		if desktop == nil {
			return service.Status{Error: "此链接无效或不受支持"}
		}
		return openMailLink(ctx, r)
	})
	bind(b, "mail.export", func(ctx context.Context, q service.MailQuery) service.Progress {
		return s.Export(ctx, q, func(ctx context.Context, raw []byte) (bool, error) {
			return saveEML(ctx, desktop, raw)
		})
	})
	bind(b, "mail.reader", func(ctx context.Context, r ReaderRequest) service.Status {
		r.Query.BodyFirst = true // No attachment downloads for the standalone reader.
		m, p, err := s.Reader(ctx, r.Query)
		if err == nil {
			err = launchReader(ctx, readerSnapshot(r, m, p))
		}
		if err != nil {
			return service.Status{Error: err.Error()}
		}
		return service.Status{}
	})
	bindWriting(b, "mail.chat", s.Chat)
	bind(b, "mail.save", s.Save)
	bind(b, "mail.compose", s.Compose)
	bind(b, "mail.send", b.outbox.start)
	bind(b, "mail.receipt", b.outbox.receipt)
	bindWriting(b, "mail.writing", s.Writing)
	bind(b, "mail.action", s.Action)
	bind(b, "mail.folder", s.Folder)
	bind(b, "mail.readFolder", s.ReadFolder)
	bind(b, "mail.deleteBatch", s.DeleteBatch)
	bind(b, "mail.move", s.Move)
	bind(b, "mail.upload", s.Upload)
	bind(b, "mail.download", s.Download)
	bind(b, "chat.open", s.OpenChat)
	bind(b, "chat.delete", s.DeleteChat)
	return b
}

func main() {
	// Dispatch before entering OmniGo. Never forward a command line containing
	// private mail to the window launcher or start the inbox monitor for a CLI.
	if len(os.Args) > 1 && (!strings.HasPrefix(os.Args[1], "-") || os.Args[1] == "--help" || os.Args[1] == "-h") {
		dir, _ := dataDir(false)
		os.Exit(mailcli.Run(context.Background(), dir, os.Args[1:], os.Stdin, os.Stdout))
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func dataDir(web bool) (string, error) {
	if dir := os.Getenv("OMNIMAIL_DATA_DIR"); dir != "" {
		return dir, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "OmniMail")
	if web {
		dir = filepath.Join(dir, "Preview")
	}
	return dir, nil
}

func (b *bindings) cliHandler(s *service.Service) func(context.Context, mailcli.Request) mailcli.Result {
	return func(ctx context.Context, req mailcli.Request) mailcli.Result {
		result := mailcli.Execute(ctx, s, req)
		if result.OK && result.ID != "" {
			folder := "sent"
			if req.Command == "draft" {
				folder = "drafts"
			}
			_, _ = b.outgoing(outgoingUpdate{Email: result.From, Folder: folder})
		}
		return result
	}
}

// Both windows draw their own background up to the native macOS controls.
func mailWindow(options omnigo.WindowOptions) *omnigo.WindowOptions {
	options.Title = "OmniMail"
	options.TitleBarStyle = omnigo.TitleBarHiddenInset
	options.TrafficLightPosition = &omnigo.Point{X: 18, Y: 17}
	options.WebTitleBarDrag = true
	return &options
}

func run() error {
	web := flag.Bool("web", false, "start a local browser preview")
	dev := flag.Bool("dev", false, "allow the local Vite origin in browser preview")
	port := flag.Int("port", 7386, "browser preview port")
	contracts := flag.Bool("contracts", false, "generate TypeScript contracts only")
	reader := flag.Bool("reader", false, "open an isolated read-only message")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected arguments, use --help for mail commands")
	}
	if *reader {
		return runReader()
	}
	if *contracts {
		b := register(context.Background(), &service.Service{})
		data, err := omniweb.GenerateTypeScriptContracts(b.web, b.events, b.streams)
		if err != nil {
			return err
		}
		return os.WriteFile("src/services.gen.ts", data, 0644)
	}

	dir, err := dataDir(*web)
	if err != nil {
		return err
	}
	// Bind RPCs first, but open the workspace only in the instance that wins
	// OmniGo's launch handoff. Hold its lock until all background writes finish.
	s := &service.Service{}
	ctx, cancel := context.WithCancel(context.Background())
	b := register(ctx, s)
	defer b.events.Close()
	var session *mailcli.Session
	defer func() {
		if session != nil {
			session.Close()
		}
	}()
	var watcher sync.WaitGroup
	watch := func() { watcher.Go(func() { s.Watch(ctx) }) }
	defer s.StopBodyWarmups()
	defer watcher.Wait()
	defer b.outbox.wait()
	defer cancel()
	start := func(context.Context) error {
		owner, err := mailcli.Acquire(dir)
		if err != nil {
			return err
		}
		session = owner
		if err := s.Open(dir, !*web); err != nil {
			return err
		}
		if err := session.Serve(ctx, b.cliHandler(s)); err != nil {
			// Retain the lock even if IPC is unavailable. The window can still
			// operate, and a second process cannot write over the workspace.
			log.Printf("OmniMail CLI unavailable: %v", err)
		}
		return nil
	}
	s.OnMail = func(update service.MailUpdate) {
		_, _ = b.publish(update)
		if !*web && update.NewCount > 0 && !update.Prefs.MuteNotifications {
			go notifyMail(ctx, update)
		}
	}
	assets, err := fs.Sub(client, "dist/client")
	if err != nil {
		return err
	}
	if *web {
		if err := start(ctx); err != nil {
			return err
		}
		watch()
		return serve(b, assets, *port, *dev)
	}
	// Install before AppKit finishes launching. A click may start a cold app,
	// so queue it until this instance owns the workspace and the UI is ready.
	clicks := make(chan string, 16)
	if err := notify.Listen(func(id string) {
		select {
		case clicks <- id:
		default:
			log.Print("OmniMail notification queue full")
		}
	}); err != nil && err != notify.ErrUnsupported {
		log.Printf("OmniMail notification listener: %v", err)
	}
	return omnigo.Run(omnigo.Options{
		Name: "OmniMail", Assets: assets, Icon: brand.AppIcon,
		Services:       []omnigo.Service{{ID: "omnimail.workspace", Start: start}},
		SingleInstance: &omnigo.SingleInstanceOptions{ID: "com.herlanai.omnimail"},
		Window: mailWindow(omnigo.WindowOptions{
			URL: "/", Width: 1280, Height: 820, MinWidth: 780, MinHeight: 560,
		}),
		Registrations: b.desktop, Events: b.events, Streams: b.streams,
		OnReady: func(app *omnigo.Application) {
			watch()
			watcher.Go(func() {
				for {
					select {
					case <-ctx.Done():
						return
					case id := <-clicks:
						watcher.Go(func() { openNotification(ctx, app, s, id) })
					}
				}
			})
		},
	})
}

func serve(b *bindings, assets fs.FS, port int, dev bool) error {
	host := fmt.Sprintf("127.0.0.1:%d", port)
	origins := []string{"http://" + host}
	if dev {
		origins = append(origins, "http://127.0.0.1:5186")
	}
	api, err := omniweb.NewHTTP(b.web, omniweb.HTTPOptions{
		Host: host, Origins: origins, Events: b.events, Streams: b.streams,
	})
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle(omniweb.Prefix, api)
	if !dev {
		static, err := omniweb.Assets(assets)
		if err != nil {
			return err
		}
		mux.Handle("/", static)
	}
	log.Printf("OmniMail http://%s", host)
	return (&http.Server{Addr: host, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe()
}

func notificationChinese(lang string) bool {
	return lang == "zh" || (lang != "en" && notify.ChineseLocale())
}

func openNotification(ctx context.Context, app *omnigo.Application, s *service.Service, id string) {
	request, cancel := context.WithTimeout(ctx, 105*time.Second)
	defer cancel()
	opened := false
	err := s.OpenNotification(request, id, func(m mailbox.Message, p service.Prefs) error {
		r := ReaderRequest{English: !notificationChinese(p.Language), Reflow: p.Reflow}
		err := launchReader(request, readerSnapshot(r, m, p))
		opened = err == nil
		return err
	})
	if err == nil || ctx.Err() != nil {
		return
	}
	if opened {
		log.Print("OmniMail could not sync the read flag for a notification")
		return
	}
	// The notification may have outlived a message or its account.
	p := s.State(ctx, struct{}{}).Prefs
	message := "Couldn’t open this message. Refresh the inbox and try again."
	if notificationChinese(p.Language) {
		message = "无法打开这封邮件，请刷新收件箱后重试。"
	}
	_, _ = app.MessageDialog(ctx, omnigo.MessageDialogOptions{Title: "OmniMail", Message: message, ParentDark: p.Dark})
}

func notifyMail(ctx context.Context, u service.MailUpdate) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	title := "1 new email"
	if notificationChinese(u.Prefs.Language) {
		title = fmt.Sprintf("收到 %d 封新邮件", u.NewCount)
	} else if u.NewCount != 1 {
		title = fmt.Sprintf("%d new emails", u.NewCount)
	}
	sender := u.Latest.FromName
	if sender == "" {
		sender = u.Latest.From
	}
	content := strings.Join(strings.Fields(sender+" "+u.Latest.Subject), " ")
	if err := notify.Show(ctx, u.NotificationID, title, u.Email, content); err != nil && ctx.Err() == nil {
		log.Printf("OmniMail notification: %v", err)
	}
}

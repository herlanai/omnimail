package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/herlanai/omnigo"
	"github.com/herlanai/omnigo/omniweb"
	brand "github.com/herlanai/omnimail/assets"
	"github.com/herlanai/omnimail/internal/notify"
	"github.com/herlanai/omnimail/internal/service"
)

// Embedding the directory (including its tracked marker) also allows building
// the development RPC host before the first frontend build.
//
//go:embed all:dist/client*
var client embed.FS

type bindings struct {
	web     *omniweb.Router
	events  *omniweb.Events
	outbox  *outbox
	publish func(service.MailUpdate) (omniweb.EventDelivery, error)
	desktop []omnigo.Registration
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
}

func register(ctx context.Context, s *service.Service) *bindings {
	b := &bindings{web: omniweb.NewRouter(0, 0), events: omniweb.NewEvents(), outbox: newOutbox(ctx, s.Send)}
	publish, err := omniweb.RegisterEvent[service.MailUpdate](b.events, "mail.updated", "")
	if err != nil {
		panic(err)
	}
	b.publish = publish
	bind(b, "app.state", s.State)
	bind(b, "app.preferences", s.Preferences)
	bind(b, "contact.update", s.Contact)
	bind(b, "account.connect", s.Connect)
	bind(b, "account.test", s.TestAccount)
	bind(b, "account.remove", s.Disconnect)
	bind(b, "model.configure", s.Configure)
	bind(b, "mail.list", s.List)
	bind(b, "mail.read", s.Read)
	bind(b, "mail.reader", func(ctx context.Context, r ReaderRequest) service.Status {
		m, p, err := s.Reader(ctx, r.Query)
		if err == nil {
			err = launchReader(ctx, ReaderInput{Subject: m.Subject, From: m.From, To: m.To, Date: m.Date.Local().Format("2006-01-02 15:04"), Body: m.Body, Glaze: p.Glaze, Dark: p.Dark, English: r.English})
		}
		if err != nil {
			return service.Status{Error: err.Error()}
		}
		return service.Status{}
	})
	bind(b, "mail.chat", s.Chat)
	bind(b, "mail.save", s.Save)
	bind(b, "mail.compose", s.Compose)
	bind(b, "mail.send", b.outbox.start)
	bind(b, "mail.receipt", b.outbox.receipt)
	bind(b, "mail.writing", s.Writing)
	bind(b, "mail.action", s.Action)
	bind(b, "mail.upload", s.Upload)
	bind(b, "mail.download", s.Download)
	bind(b, "chat.open", s.OpenChat)
	bind(b, "chat.delete", s.DeleteChat)
	return b
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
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
	if *reader {
		return runReader()
	}
	if *contracts {
		b := register(context.Background(), &service.Service{})
		data, err := omniweb.GenerateTypeScriptWithEvents(b.web, b.events)
		if err != nil {
			return err
		}
		return os.WriteFile("src/services.gen.ts", data, 0644)
	}

	dir := os.Getenv("OMNIMAIL_DATA_DIR")
	if dir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(root, "OmniMail")
		if *web {
			dir = filepath.Join(dir, "Preview")
		}
	}
	s, err := service.New(dir, !*web)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := register(ctx, s)
	defer b.events.Close()
	defer b.outbox.wait()
	defer cancel()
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
		go s.Watch(ctx)
		return serve(b, assets, *port, *dev)
	}
	return omnigo.Run(omnigo.Options{
		Name: "OmniMail", Assets: assets, Icon: brand.AppIcon,
		SingleInstance: &omnigo.SingleInstanceOptions{ID: "com.herlanai.omnimail"},
		Window: mailWindow(omnigo.WindowOptions{
			URL: "/", Width: 1280, Height: 820, MinWidth: 780, MinHeight: 560,
		}),
		Registrations: b.desktop, Events: b.events,
		OnReady: func(*omnigo.Application) { go s.Watch(ctx) },
	})
}

func serve(b *bindings, assets fs.FS, port int, dev bool) error {
	host := fmt.Sprintf("127.0.0.1:%d", port)
	origins := []string{"http://" + host}
	if dev {
		origins = append(origins, "http://127.0.0.1:5186")
	}
	api, err := omniweb.NewHTTP(b.web, omniweb.HTTPOptions{Host: host, Origins: origins, Events: b.events})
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

func notifyMail(ctx context.Context, u service.MailUpdate) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	title := "1 new email"
	lang := u.Prefs.Language
	if lang == "zh" || (lang != "en" && notify.ChineseLocale()) {
		title = fmt.Sprintf("收到 %d 封新邮件", u.NewCount)
	} else if u.NewCount != 1 {
		title = fmt.Sprintf("%d new emails", u.NewCount)
	}
	sender := u.Latest.FromName
	if sender == "" {
		sender = u.Latest.From
	}
	content := strings.Join(strings.Fields(sender+" "+u.Latest.Subject), " ")
	id := fmt.Sprintf("mail-%x", sha256.Sum256([]byte(u.Email+"\x00"+u.Latest.ID)))
	if err := notify.Show(ctx, id, title, u.Email, content); err != nil && ctx.Err() == nil {
		log.Printf("OmniMail notification: %v", err)
	}
}

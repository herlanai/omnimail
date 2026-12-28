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
	"time"

	"github.com/herlanai/omnigo"
	"github.com/herlanai/omnigo/omniweb"
	brand "github.com/herlanai/omnimail/assets"
	"github.com/herlanai/omnimail/internal/service"
)

// Embedding the directory (including its tracked marker) also allows building
// the development RPC host before the first frontend build.
//
//go:embed all:dist/client*
var client embed.FS

type bindings struct {
	web     *omniweb.Router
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

func register(s *service.Service) *bindings {
	b := &bindings{web: omniweb.NewRouter(0, 0)}
	bind(b, "app.state", s.State)
	bind(b, "app.preferences", s.Preferences)
	bind(b, "contact.update", s.Contact)
	bind(b, "account.connect", s.Connect)
	bind(b, "account.test", s.TestAccount)
	bind(b, "google.configure", s.ConfigureGoogle)
	bind(b, "google.connect", s.ConnectGoogle)
	bind(b, "google.cancel", s.CancelGoogle)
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
	bind(b, "mail.send", s.Send)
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
		data, err := omniweb.GenerateTypeScript(register(&service.Service{}).web)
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
	b := register(s)
	assets, err := fs.Sub(client, "dist/client")
	if err != nil {
		return err
	}
	if *web {
		return serve(b.web, assets, *port, *dev)
	}
	return omnigo.Run(omnigo.Options{
		Name: "OmniMail", Assets: assets, Icon: brand.AppIcon,
		SingleInstance: &omnigo.SingleInstanceOptions{ID: "com.herlanai.omnimail"},
		Window: mailWindow(omnigo.WindowOptions{
			URL: "/", Width: 1280, Height: 820, MinWidth: 780, MinHeight: 560,
		}),
		Registrations: b.desktop,
	})
}

func serve(router *omniweb.Router, assets fs.FS, port int, dev bool) error {
	host := fmt.Sprintf("127.0.0.1:%d", port)
	origins := []string{"http://" + host}
	if dev {
		origins = append(origins, "http://127.0.0.1:5186")
	}
	api, err := omniweb.NewHTTP(router, omniweb.HTTPOptions{Host: host, Origins: origins})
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

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing/fstest"
	"time"

	"github.com/herlanai/omnigo"
	brand "github.com/herlanai/omnimail/assets"
)

// ReaderInput is a snapshot of the visible text, never an account, full
// mailbox object, attachment or HTML document.
type ReaderInput struct {
	Subject string `json:"subject"`
	From    string `json:"from"`
	To      string `json:"to"`
	Date    string `json:"date"`
	Body    string `json:"body"`
	Dark    bool   `json:"dark"`
	Glaze   string `json:"glaze"`
	English bool   `json:"english"`
}

const readerLimit = 16 << 20

var errReader = errors.New("无法打开独立阅读窗口，请重试")

// Launch the same executable directly. Never put message data on the command
// line, in an environment variable, in the URL or in a temporary file.
func launchReader(ctx context.Context, r ReaderInput) error {
	executable, err := os.Executable()
	if err != nil {
		return errReader
	}
	cmd := exec.Command(executable, "-reader")
	cmd.Dir = filepath.Dir(executable)
	// Only pass the environment used for the native window, not application
	// configuration, credentials, project paths or OmniGo build switches.
	cmd.Env = []string{}
	for _, key := range []string{"HOME", "USER", "TMPDIR", "LANG", "LC_ALL", "__CF_USER_TEXT_ENCODING", "SystemRoot", "TEMP", "TMP", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	return startReader(ctx, cmd, r)
}

func startReader(ctx context.Context, cmd *exec.Cmd, r ReaderInput) error {
	data, err := json.Marshal(r)
	if err != nil || len(data) > readerLimit || ctx.Err() != nil {
		return errReader
	}
	cmd.Stdin = bytes.NewReader(data)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errReader
	}
	defer stdout.Close()
	if cmd.Start() != nil {
		return errReader
	}
	// The RPC context only supervises startup. Canceling it after the call
	// returns must not close an already-open reader window.
	ready := make(chan bool, 1)
	go func() {
		var ack [1]byte
		_, err := io.ReadFull(stdout, ack[:])
		ready <- err == nil && ack[0] == '1'
		_ = cmd.Wait()
	}()
	select {
	case ok := <-ready:
		if ok {
			return nil
		}
	case <-ctx.Done():
	case <-time.After(12 * time.Second):
	}
	_ = cmd.Process.Kill()
	return errReader
}

func readSnapshot(src io.Reader) (ReaderInput, error) {
	var r ReaderInput
	data, err := io.ReadAll(io.LimitReader(src, readerLimit+1))
	if err != nil || len(data) > readerLimit {
		return r, errReader
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' || json.Unmarshal(data, &r) != nil {
		return ReaderInput{}, errReader
	}
	switch r.Glaze {
	case "ivory", "celadon", "mist", "rose", "lilac":
	default:
		r.Glaze = "ivory"
	}
	return r, nil
}

func runReader() error {
	r, err := readSnapshot(os.Stdin)
	if err != nil {
		return err
	}
	page, err := readerPage(r)
	if err != nil {
		return err
	}
	// OmniGo hosts local assets on loopback. Serve a blank shell at the public
	// root and expose the message only at the window's unguessable path.
	path := "/reader/" + rand.Text()
	return omnigo.Run(omnigo.Options{
		Name: "OmniMail Reader", Icon: brand.AppIcon,
		Assets: fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>OmniMail</title>")}},
		Window: mailWindow(omnigo.WindowOptions{
			URL: path, Width: 820, Height: 760, MinWidth: 420, MinHeight: 340,
		}),
		Registrations: []omnigo.Registration{omnigo.Route("GET "+path, page)},
		OnReady:       func(*omnigo.Application) { _, _ = os.Stdout.Write([]byte("1")) },
	})
}

func readerPage(r ReaderInput) (http.Handler, error) {
	var buf bytes.Buffer
	if err := readerTemplate.Execute(&buf, r); err != nil {
		return nil, errReader
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(buf.Bytes())
	}), nil
}

var readerTemplate = template.Must(template.New("reader").Parse(`<!doctype html>
<html lang="{{if .English}}en{{else}}zh-CN{{end}}" data-cera-glaze="{{.Glaze}}" data-dark="{{.Dark}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="format-detection" content="telephone=no, email=no, address=no, date=no">
<title>OmniMail</title>
<style>
* { box-sizing: border-box }
html { color-scheme: light; --light: #eae7e2; --dark: #343434; --glaze: var(--light);
  --base: #fffefa; --ink: #2d2c2a; --muted: #686661; --line: #47392623;
  --edge: #ffffffdf; --shade: #574b3f24; --button: #fff }
[data-cera-glaze="celadon"] { --light:#ccded6; --dark:#2a3f38 }
[data-cera-glaze="mist"] { --light:#cedbea; --dark:#30394a }
[data-cera-glaze="rose"] { --light:#e9d4cd; --dark:#473533 }
[data-cera-glaze="lilac"] { --light:#dcd5e8; --dark:#3c3549 }
html[data-dark="true"] { color-scheme:dark; --glaze:var(--dark); --base:#131415;
  --ink:#f5f3ef; --muted:#bcbab4; --line:#ffffff26; --edge:#ffffff23;
  --shade:#06050485; --button:#646260 }
body { margin:0; height:100vh; display:flex; flex-direction:column; overflow:hidden; background:var(--glaze);
  background:radial-gradient(ellipse at 50% 34%, light-dark(#ffffff4d, #ffffff04), transparent 75%), color-mix(in srgb,var(--glaze) 42%,var(--base));
  color:var(--ink); font:14px/1.6 -apple-system,BlinkMacSystemFont,"PingFang SC","Microsoft YaHei",sans-serif;
  -webkit-font-smoothing:antialiased; -webkit-user-select:text; user-select:text; overflow-wrap:anywhere }
[data-omnigo-drag] { flex:none; height:max(var(--omnigo-titlebar-height, 44px), var(--omnigo-titlebar-controls-bottom, 31px));
  -webkit-user-select:none; user-select:none }
main { flex:1; min-height:0; overflow:auto; padding:10px clamp(16px,4.5vw,40px) 40px }
article { max-width:760px; margin:auto; border-radius:26px; padding:clamp(22px,5.5vw,48px);
  background:var(--base); background:color-mix(in srgb,var(--glaze) 28%,var(--base));
  box-shadow:inset 1px 1px 1px var(--edge), inset -1px -1px 2px var(--shade), 1px 3px 6px var(--shade), 6px 12px 30px var(--shade) }
header { display:flex; align-items:flex-start; gap:18px }
h1 { flex:1; min-width:0; font-size:clamp(20px,3vw,25px); letter-spacing:-.025em; line-height:1.42; margin:5px 0 0; font-weight:640 }
.stamp { flex:none; width:44px; height:44px; display:grid; place-items:center; border-radius:15px;
  color:var(--muted); background:linear-gradient(145deg,var(--button),var(--glaze));
  box-shadow:inset 1px 1px 1px var(--edge),inset -1px -2px 2px var(--shade), 1px 3px 5px var(--shade) }
dl { display:grid; grid-template-columns:max-content minmax(0,1fr); gap:5px 18px; margin:24px 0; color:var(--muted); font-size:13px }
dd { margin:0; color:var(--ink); unicode-bidi:plaintext }
hr { margin:0; border:0; height:1px; background:var(--line); box-shadow:0 1px var(--edge) }
.message { margin:26px 0 0; font-size:16px; line-height:1.85; white-space:pre-wrap; unicode-bidi:plaintext; tab-size:4 }
</style>
</head>
<body>
<div data-omnigo-drag aria-hidden="true"></div>
<main>
<article>
<header>
<h1 dir="auto">{{if .Subject}}{{.Subject}}{{else if .English}}No subject{{else}}无主题{{end}}</h1>
<div class="stamp" aria-hidden="true"><svg width="23" height="23" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linejoin="round">
<rect x="2.5" y="4.5" width="19" height="15" rx="3"/><path d="M3 6.5 11 12a2 2 0 0 0 2 0l8-5.5"/></svg></div>
</header>
<dl>
<dt>{{if .English}}From{{else}}发件人{{end}}</dt><dd>{{if .From}}{{.From}}{{else}}—{{end}}</dd>
<dt>{{if .English}}To{{else}}收件人{{end}}</dt><dd>{{if .To}}{{.To}}{{else}}—{{end}}</dd>
{{if .Date}}<dt>{{if .English}}Date{{else}}时间{{end}}</dt><dd>{{.Date}}</dd>{{end}}
</dl>
<hr>
<div class="message">{{if .Body}}{{.Body}}{{else if .English}}(No plain text to display){{else}}（没有可显示的纯文本内容）{{end}}</div>
</article>
</main>
</body>
</html>`))

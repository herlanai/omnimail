package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"
	"unicode"

	"github.com/herlanai/omnigo"
	brand "github.com/herlanai/omnimail/assets"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/service"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Only visible headers, text, the optional summary and sanitized fragment cross the pipe.
type ReaderInput struct {
	Subject      string `json:"subject"`
	From         string `json:"from"`
	To           string `json:"to"`
	Date         string `json:"date"`
	Body         string `json:"body"`
	Summary      string `json:"summary,omitempty"`
	RichBody     string `json:"richBody,omitempty"`
	ManualImages bool   `json:"manualImages,omitempty"`
	Reflow       bool   `json:"reflow,omitempty"`
	Dark         bool   `json:"dark"`
	Glaze        string `json:"glaze"`
	English      bool   `json:"english"`
}

func readerSnapshot(r ReaderRequest, m mailbox.Message, p service.Prefs) ReaderInput {
	if m.AISummary != nil {
		r.Summary = m.AISummary.Text
	}
	snapshot := ReaderInput{
		Subject: m.Subject, From: m.From, To: m.To, Date: m.Date.Local().Format("2006-01-02 15:04"),
		Body: m.Body, Summary: strings.TrimSpace(r.Summary), Glaze: p.Glaze, Dark: p.Dark, English: r.English,
	}
	if !r.Plain {
		snapshot.Reflow = r.Reflow
		snapshot.RichBody = m.RichBody
		snapshot.ManualImages = m.Folder == "drafts" || r.Query.Folder == "drafts" || m.RichBody == ""
		if snapshot.RichBody == "" {
			// Local drafts may have editor HTML only. Never pass that source through.
			snapshot.RichBody = mailbox.SafeHTML(m.HTML)
		}
	}
	return snapshot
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
	if runtime.GOOS == "linux" {
		// OmniGo uses xdg-open or gio; do not inherit a project-specific PATH.
		cmd.Env = append(cmd.Env, "PATH=/usr/local/bin:/usr/bin:/bin")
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
		Registrations: []omnigo.Registration{omnigo.Route("GET "+path, page), omnigo.Route("POST "+path, page)},
		OnReady:       func(*omnigo.Application) { _, _ = os.Stdout.Write([]byte("1")) },
	})
}

func readerFragment(r ReaderInput) template.HTML {
	// The -reader pipe is an input boundary. Rebuild even cached fragments
	// using the same allowlist as incoming mail before treating them as HTML.
	clean := mailbox.SafeHTML(r.RichBody)
	if clean == "" || !r.Reflow {
		return template.HTML(clean)
	}

	nodes, err := html.ParseFragment(strings.NewReader(clean), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return ""
	}
	var out strings.Builder
	for _, n := range nodes {
		reflowReaderNode(n, nil)
		if err := html.Render(&out, n); err != nil {
			return ""
		}
	}
	return template.HTML(out.String())
}

// Only layout tables may lose spacer cells. Work on direct rows after nested
// tables have been reflowed so an empty wrapper doesn't count as content.
func reflowLayoutTable(table *html.Node, visible map[*html.Node]bool) bool {
	var role string
	for _, a := range table.Attr {
		if a.Key == "role" {
			role = a.Val
		}
	}
	if role == "table" {
		return false
	}
	type tableRow struct {
		node   *html.Node
		cells  []*html.Node
		filled bool
	}
	var rows []tableRow
	var spans bool
	multi, filled, filledMulti := 0, 0, 0
	width, first, last := 0, -1, -1
	for group := range table.ChildNodes() {
		if role == "" && (group.DataAtom == atom.Thead || group.DataAtom == atom.Caption) {
			return false
		}
		for row := range group.ChildNodes() {
			if row.DataAtom != atom.Tr {
				continue
			}
			r := tableRow{node: row}
			for cell := range row.ChildNodes() {
				if role == "" && cell.DataAtom == atom.Th {
					return false
				}
				if cell.DataAtom != atom.Td && cell.DataAtom != atom.Th {
					continue
				}
				for _, a := range cell.Attr {
					if (a.Key == "rowspan" || a.Key == "colspan") && a.Val != "1" {
						spans = true
					}
				}
				i := len(r.cells)
				r.cells = append(r.cells, cell)
				if visible[cell] {
					r.filled = true
					if first < 0 || i < first {
						first = i
					}
					last = max(last, i)
				}
			}
			if len(rows) == 0 {
				width = len(r.cells)
			} else if width != len(r.cells) {
				width = -1
			}
			rows = append(rows, r)
			if r.filled {
				filled++
			}
			if len(r.cells) > 1 {
				multi++
				if r.filled {
					filledMulti++
				}
			}
		}
	}
	// Legacy newsletters also use unmarked wrappers with empty side gutters.
	centered := !spans && first > 0 && first == last && last+1 < width
	layout := role == "presentation" || multi == 0 || centered ||
		(len(rows) == 1 && table.Parent != nil && table.Parent.DataAtom == atom.Td)
	if !layout {
		for n := range table.Descendants() {
			if n.DataAtom == atom.Table {
				layout = true
				break
			}
		}
	}
	if !layout {
		return false
	}

	// Preserve repeated columns, including missing values. Spans shift cell
	// indices, so never trim individual columns from an aligned spanning grid.
	aligned := filledMulti >= 2 && first < last
	if spans {
		aligned = multi >= 2 && filled >= 2
	}
	if !aligned {
		table.Attr = append(table.Attr, html.Attribute{Key: "class", Val: "stack"})
	} else if spans || width < 0 {
		return true
	}
	for _, r := range rows {
		if !r.filled {
			r.node.Parent.RemoveChild(r.node)
			continue
		}
		for i, cell := range r.cells {
			if (aligned && (i < first || i > last)) || (!aligned && !visible[cell]) {
				r.node.RemoveChild(cell)
			}
		}
	}
	return true
}

// Strip presentation attributes only from this copy. Keep semantic tags,
// text direction, table spans and verified images. Suppress layout spacers
// without dropping empty cells that define columns in actual data tables.
func reflowReaderNode(n *html.Node, cells map[*html.Node]bool) bool {
	if n.Type == html.TextNode {
		return strings.TrimFunc(n.Data, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("\u200b\u200c\u200d\u2060\ufeff", r)
		}) != ""
	}
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool {
		return a.Key == "style" || a.Key == "width" || a.Key == "height"
	})
	if n.DataAtom == atom.Table {
		cells = make(map[*html.Node]bool)
	}
	// An otherwise blank layout cell may be the destination of a contents link.
	visible := n.DataAtom == atom.Img || n.DataAtom == atom.Hr ||
		slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "data-reader-anchor" })
	for child := range n.ChildNodes() {
		if reflowReaderNode(child, cells) {
			visible = true
		}
	}
	switch n.DataAtom {
	case atom.Td, atom.Th:
		if cells != nil {
			cells[n] = visible
		}
	case atom.Table:
		return !reflowLayoutTable(n, cells) || visible
	}
	return visible
}

// Each external link is an explicit submit control, with an opaque key bound
// to this page. Neither loading the document nor following a fragment can
// launch a browser. No script or sender-supplied form is needed.
type readerLinks map[string]string

func (links readerLinks) button(n *html.Node, raw string) {
	key := rand.Text()
	links[key] = raw
	n.Data, n.DataAtom = "button", atom.Button
	n.Attr = append(n.Attr,
		html.Attribute{Key: "class", Val: "reader-link"},
		html.Attribute{Key: "role", Val: "link"},
		html.Attribute{Key: "type", Val: "submit"},
		html.Attribute{Key: "form", Val: "reader-open"},
		html.Attribute{Key: "name", Val: "link"},
		html.Attribute{Key: "value", Val: key},
		html.Attribute{Key: "title", Val: raw},
	)
}

func readerAnchor(name string) string {
	return "reader-section-" + base64.RawURLEncoding.EncodeToString([]byte(name))
}

func (links readerLinks) formatted(markup template.HTML) template.HTML {
	if !strings.Contains(string(markup), "<a ") && !strings.Contains(string(markup), "://") {
		return markup
	}
	nodes, err := html.ParseFragment(strings.NewReader(string(markup)), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return ""
	}
	doc := &html.Node{Type: html.DocumentNode}
	for _, node := range nodes {
		doc.AppendChild(node)
	}
	for n := range doc.Descendants() {
		if n.Type == html.TextNode {
			links.linkText(n)
			continue
		}
		var external string
		for i, attr := range n.Attr {
			switch attr.Key {
			case "data-reader-anchor":
				n.Attr[i] = html.Attribute{Key: "id", Val: readerAnchor(attr.Val)}
			case "href":
				if strings.HasPrefix(attr.Val, "#") {
					name, _ := url.PathUnescape(attr.Val[1:])
					n.Attr[i].Val = "#" + readerAnchor(name)
				} else {
					external = attr.Val
				}
			}
		}
		if external != "" {
			n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == "href" })
			links.button(n, external)
		}
	}
	return renderReaderBody(doc)
}

var readerURL = regexp.MustCompile(`(?i)https?://[^\s\p{Z}<>"'\x00-\x1f]+`)

func (links readerLinks) linkText(n *html.Node) {
	text := n.Data
	if len(text) > 256<<10 || !strings.Contains(text, "://") {
		return
	}
	for p := range n.Ancestors() {
		switch p.DataAtom {
		case atom.Button, atom.A, atom.Code, atom.Pre:
			return
		}
	}
	// Insert before the current node so traversal never revisits link labels.
	offset := 0
	for _, loc := range readerURL.FindAllStringIndex(text, max(0, 16000-len(links))) {
		start := loc[0]
		// Leave quoted HTML attribute examples in a plain message literal.
		if start >= 2 && text[start-2] == '=' && (text[start-1] == '"' || text[start-1] == '\'') {
			continue
		}
		raw := strings.TrimRight(text[start:loc[1]], ".,;:!?)，。；：！？）")
		if !mailbox.IsWebLink(raw) {
			continue
		}
		if start > offset {
			n.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: text[offset:start]}, n)
		}
		button := &html.Node{Type: html.ElementNode}
		links.button(button, raw)
		button.AppendChild(&html.Node{Type: html.TextNode, Data: raw})
		n.Parent.InsertBefore(button, n)
		offset = start + len(raw)
	}
	n.Data = text[offset:]
}

func (links readerLinks) plain(text string) template.HTML {
	doc := &html.Node{Type: html.DocumentNode}
	n := &html.Node{Type: html.TextNode, Data: text}
	doc.AppendChild(n)
	links.linkText(n)
	return renderReaderBody(doc)
}

func renderReaderBody(doc *html.Node) template.HTML {
	var out strings.Builder
	if err := html.Render(&out, doc); err != nil {
		return ""
	}
	return template.HTML(out.String())
}

func readerPage(r ReaderInput) (http.Handler, error) {
	return readerPageWith(r, openMailLink)
}

func readerPageWith(r ReaderInput, open func(context.Context, LinkInput) service.Status) (http.Handler, error) {
	return readerPageWithImages(r, open, mailbox.FetchRemoteImage)
}

func readerPageWithImages(r ReaderInput, open func(context.Context, LinkInput) service.Status, fetch readerImageFetcher) (http.Handler, error) {
	links := readerLinks{}
	images := &readerImages{source: links.formatted(readerFragment(r))}
	formatted := images.body()
	if images.Total > 0 && !r.ManualImages {
		// Only the initial display may trigger a local request. The hide
		// action stays valid even if the first download is still in flight.
		images.Nonce, images.HideKey = rand.Text(), rand.Text()
	}
	data := struct {
		ReaderInput
		Images               *readerImages
		Formatted, Plain     template.HTML
		HasLinks, OpenFailed bool
	}{ReaderInput: r, Images: images, Formatted: formatted}
	if data.Formatted == "" {
		data.Plain = links.plain(r.Body)
	}
	data.HasLinks = len(links) > 0
	var buf bytes.Buffer
	if err := readerTemplate.Execute(&buf, data); err != nil {
		return nil, errReader
	}
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mu.Lock()
		defer mu.Unlock()
		policy := "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
		if images.Nonce != "" {
			policy += "; script-src 'nonce-" + images.Nonce + "'; connect-src 'self'"
		}
		w.Header().Set("Content-Security-Policy", policy)
		switch req.Method {
		case http.MethodGet, http.MethodHead:
			_, _ = w.Write(buf.Bytes())
		case http.MethodPost:
			req.Body = http.MaxBytesReader(w, req.Body, 256)
			site := req.Header.Get("Sec-Fetch-Site")
			if (site != "" && site != "same-origin") || req.ParseForm() != nil || len(req.PostForm) != 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if keys := req.PostForm["images"]; len(keys) == 1 {
				if !images.action(req.Context(), keys[0], fetch) {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				data.Formatted = images.body()
				buf.Reset()
				if err := readerTemplate.Execute(&buf, data); err != nil {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				// Reloading the window must not resubmit a download.
				w.Header().Set("Location", req.URL.EscapedPath())
				w.WriteHeader(http.StatusSeeOther)
				return
			}
			if len(req.PostForm["link"]) != 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			raw, ok := links[req.PostForm.Get("link")]
			if !ok {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if result := open(req.Context(), LinkInput{URL: raw}); result.Error != "" {
				failed := data
				failed.OpenFailed = true
				_ = readerTemplate.Execute(w, failed)
				return
			}
			w.WriteHeader(http.StatusNoContent) // Keep the reader and its scroll position.
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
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
[data-omnigo-drag] { flex:none; height:max(48px, var(--omnigo-titlebar-height, 44px), var(--omnigo-titlebar-controls-bottom, 31px));
  -webkit-user-select:none; user-select:none }
main { flex:1; min-height:0; overflow:auto; padding:10px clamp(16px,4.5vw,40px) 40px }
article { max-width:760px; margin:auto; border-radius:26px; padding:clamp(22px,5.5vw,48px);
  background:var(--base); background:color-mix(in srgb,var(--glaze) 28%,var(--base));
  box-shadow:inset 1px 1px 1px var(--edge), inset -1px -1px 2px var(--shade), 1px 3px 6px var(--shade), 6px 12px 30px var(--shade) }
{{if .Summary}}
.ai-summary { margin-top:20px; border-radius:16px;
  background:linear-gradient(145deg,light-dark(#f7f3ff,#332e40),light-dark(#ede7f5,#2c2836));
  box-shadow:inset 1px 1px 1px var(--edge), inset -1px -1px 2px var(--shade), 1px 2px 4px var(--shade) }
.ai-summary summary { display:flex; align-items:center; gap:8px; padding:11px 16px; border-radius:inherit;
  color:light-dark(#69558f,#d0bdf6); font-size:13px; font-weight:630; cursor:pointer;
  list-style:none; -webkit-user-select:none; user-select:none }
.ai-summary summary::-webkit-details-marker { display:none }
.ai-summary summary::after { content:""; width:6px; height:6px; margin-left:auto; margin-right:3px;
  border:solid currentColor; border-width:0 1.5px 1.5px 0; transform:rotate(-45deg) }
.ai-summary[open] summary::after { transform:translateY(-2px) rotate(45deg) }
.ai-summary p { margin:0; padding:0 16px 14px; white-space:pre-wrap; unicode-bidi:plaintext; line-height:1.65 }
.ai-summary + :is(.message,.formatted) { margin-top:20px }
{{end}}
header { display:flex; align-items:flex-start; gap:18px }
header > h1 { flex:1; min-width:0; font-size:clamp(20px,3vw,25px); letter-spacing:-.025em; line-height:1.42; margin:5px 0 0; font-weight:640 }
.stamp { flex:none; width:44px; height:44px; display:grid; place-items:center; border-radius:15px;
  color:var(--muted); background:linear-gradient(145deg,var(--button),var(--glaze));
  box-shadow:inset 1px 1px 1px var(--edge),inset -1px -2px 2px var(--shade), 1px 3px 5px var(--shade) }
article > dl { display:grid; grid-template-columns:max-content minmax(0,1fr); gap:5px 18px; margin:24px 0; color:var(--muted); font-size:13px }
article > dl > dd { margin:0; color:var(--ink); unicode-bidi:plaintext }
article > hr { margin:0; border:0; height:1px; background:var(--line); box-shadow:0 1px var(--edge) }
{{if .Images.Total}}
button.stamp { border:0; cursor:pointer; padding:0; color:var(--ink); anchor-name:--reader-more }
button.stamp:is(:active,:has(+ :popover-open)) { box-shadow:inset 1px 2px 4px var(--shade) }
#reader-actions { position:fixed; inset:auto; margin:0; padding:7px; border:0; border-radius:17px;
  position-anchor:--reader-more;
  top:calc(max(48px,var(--omnigo-titlebar-height,44px),var(--omnigo-titlebar-controls-bottom,31px)) + 62px + clamp(22px,5.5vw,48px));
  right:calc(max(clamp(16px,4.5vw,40px),50vw - 380px) + clamp(22px,5.5vw,48px));
  top:calc(anchor(bottom) + 8px); right:anchor(right);
  width:min(212px,100vw - 32px); max-height:50vh; overflow:auto; color:var(--ink);
  background:color-mix(in srgb,var(--glaze) 60%,var(--base));
  box-shadow:inset 1px 1px 1px var(--edge),inset -1px -1px 2px var(--shade),1px 3px 6px var(--shade),6px 12px 30px var(--shade) }
.reader-images span { display:block; padding:4px 11px; color:var(--muted); font-size:12px }
.reader-images button:not([hidden]) { display:flex; align-items:center; gap:10px; padding:8px 11px; width:100%;
  font:inherit; font-weight:500; text-align:start; cursor:pointer; color:inherit; border:0; border-radius:10px; background:transparent }
.reader-images svg { color:var(--muted); flex:none; fill:none; stroke:currentColor; stroke-width:1.7; stroke-linecap:round; stroke-linejoin:round }
.reader-images button:is(:hover,:focus-visible) { background:var(--line) }
{{end}}
.message { margin:26px 0 0; font-size:16px; line-height:1.8; white-space:pre-wrap; unicode-bidi:plaintext; tab-size:4 }
.formatted { margin-top:26px; overflow:auto; font-size:16px; line-height:1.5; unicode-bidi:isolate }
.formatted:has([style*="color:"]) { color-scheme:light; color:#202124; background:#fff }
.formatted :is(table,div,figure,img) { max-width:100% }
.formatted table { font:inherit; color:inherit }
.formatted table[role="presentation"] { border-spacing:0 }
.reader-link { appearance:none; display:inline; margin:0; padding:0; border:0; background:none; color:LinkText;
  max-width:100%; font:inherit; letter-spacing:inherit; text-align:inherit; white-space:inherit;
  text-decoration:underline; cursor:pointer; overflow-wrap:anywhere }
.reader-link:focus-visible { outline:2px solid Highlight; outline-offset:2px }
.formatted :is(td,th) { overflow-wrap:anywhere }
.formatted img { height:auto }
.formatted pre { white-space:pre-wrap }
.formatted > p:first-child { margin-top:0 }
/* Restrict the reading defaults to unstyled mail and explicit reflow. */
.formatted:not(:has([style],table[role="presentation"],table table)),
.reflow { line-height:1.8 }
.formatted:not(:has([style],table[role="presentation"],table table)) :is(h1,h2,h3),
.reflow :is(h1,h2,h3,h4,h5,h6) { font-size:1.05em; line-height:1.4; font-weight:600; margin:1em 0 .5em }
.formatted:not(:has([style],table[role="presentation"],table table)) h1,
.reflow h1 { font-size:1.35em }
.formatted:not(:has([style],table[role="presentation"],table table)) h2,
.reflow h2 { font-size:1.18em }
.formatted:not(:has([style],table[role="presentation"],table table)) > :first-child,
.reflow > :first-child { margin-top:0 }
.formatted:not(:has([style],table[role="presentation"],table table)) blockquote,
.reflow blockquote { margin:0 0 1em; padding-inline-start:1em; border-inline-start:3px solid var(--line); color:var(--muted) }
.formatted:not(.reflow):not(:has([style],table[role="presentation"],table table))
  :is(table[role="table"],table:has(th,thead,caption,tr + tr > td + td)) > * > tr > :is(td,th) {
  padding:6px 10px; text-align:start }
.reflow :is(p,ul,ol,figure,pre) { margin:0 0 1em }
.reflow :is(ul,ol) { padding-inline-start:1.5em }
.reflow :is(center,th) { text-align:start }
.reflow mark { background:none; color:inherit; font-weight:600 }
.reflow table { border-collapse:collapse }
.reflow table.stack,
.reflow table.stack > :is(thead,tbody,tfoot),
.reflow table.stack > * > tr,
.reflow table.stack > * > tr > :is(td,th) { display:block; padding:0 }
.reflow table.stack > * > tr + tr,
.reflow table.stack > * > tr > :is(td,th) + :is(td,th) { margin-top:.8em }
.reflow table:not(.stack) { width:100% }
.reflow table[role="presentation"]:not(.stack) { table-layout:fixed }
.reflow table[role="presentation"]:not(.stack) > * > tr + tr > :is(td,th) { padding-top:.5em }
.reflow table:not(.stack,[role="presentation"]) > * > tr > :is(td,th) { border:1px solid var(--line); padding:5px 10px }
.reflow :is(td,th) > :first-child { margin-top:0 }
.reflow :is(td,th) > :last-child { margin-bottom:0 }
</style>
</head>
<body>
<div data-omnigo-drag aria-hidden="true"></div>
{{if .HasLinks}}<form hidden id="reader-open" method="post"></form>{{end}}
<main>
<article>
{{if .OpenFailed}}<p role="alert">{{if .English}}Could not open the link. Check your default browser.{{else}}无法打开链接，请检查默认浏览器{{end}}</p>{{end}}
<header>
<h1 dir="auto">{{if .Subject}}{{.Subject}}{{else if .English}}No subject{{else}}无主题{{end}}</h1>
{{if .Images.Total}}
{{$more := "更多操作"}}{{if .English}}{{$more = "More actions"}}{{end}}
<button class="stamp" type="button" popovertarget="reader-actions" aria-label="{{$more}}" title="{{$more}}">
<svg width="21" height="21" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="1.75"/><circle cx="12" cy="12" r="1.75"/><circle cx="19" cy="12" r="1.75"/></svg>
</button>
<div id="reader-actions" popover="auto">
{{with .Images}}<form class="reader-images" method="post" aria-label="{{$more}}">
{{if .Nonce}}<span role="status">{{if $.English}}Loading images…{{else}}正在加载图片…{{end}}</span>
{{else if .Failed}}<span role="status">{{if $.English}}Failed to load {{.Failed}} of {{.Total}} images{{else}}{{.Failed}} 张图片加载失败{{end}}</span>{{end}}
{{if .LoadKey}}<button type="submit" name="images" value="{{.LoadKey}}" {{if .Nonce}}hidden{{end}} title="{{if $.English}}Image hosts may learn you opened this message{{else}}图片提供方可能获知你打开了此邮件{{end}}">
{{if or .Failed .Nonce}}<svg aria-hidden="true" width="17" height="17" viewBox="0 0 24 24"><path d="M3 12a9 9 0 0 1 15.36-6.36L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.36 6.36L3 16M3 21v-5h5"/></svg>
{{if $.English}}Retry images{{else}}重试图片{{end}}
{{else}}<svg aria-hidden="true" width="17" height="17" viewBox="0 0 24 24"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="m21 15-5-5L5 21"/></svg>
{{if $.English}}Load images{{else}}加载图片{{end}}{{end}}</button>{{end}}
{{if .HideKey}}<button type="submit" name="images" value="{{.HideKey}}">
<svg aria-hidden="true" width="17" height="17" viewBox="0 0 24 24"><path d="M2 2l20 20M9 3h10a2 2 0 0 1 2 2v10l-5-5-1 1M20.5 20.5 19 21H5a2 2 0 0 1-2-2V5l1-1M5 21l8-8"/></svg>
{{if $.English}}Hide images{{else}}隐藏图片{{end}}</button>{{end}}
</form>{{end}}
</div>
{{else}}
<div class="stamp" aria-hidden="true"><svg width="23" height="23" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linejoin="round">
<rect x="2.5" y="4.5" width="19" height="15" rx="3"/><path d="M3 6.5 11 12a2 2 0 0 0 2 0l8-5.5"/></svg></div>
{{end}}
</header>
<dl>
<dt>{{if .English}}From{{else}}发件人{{end}}</dt><dd>{{if .From}}{{.From}}{{else}}—{{end}}</dd>
<dt>{{if .English}}To{{else}}收件人{{end}}</dt><dd>{{if .To}}{{.To}}{{else}}—{{end}}</dd>
{{if .Date}}<dt>{{if .English}}Date{{else}}时间{{end}}</dt><dd>{{.Date}}</dd>{{end}}
</dl>
<hr>
{{if .Summary}}<details class="ai-summary" open>
<summary><svg aria-hidden="true" width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
<path d="M10 3c1.1 7.6 1.9 8.4 9 9.5-7.1 1.1-7.9 1.9-9 9.5-1.1-7.6-1.9-8.4-9-9.5C8.1 11.4 8.9 10.6 10 3ZM19 2v6m-3-3h6"/></svg>
{{if .English}}AI summary{{else}}AI 摘要{{end}}</summary>
<p dir="auto">{{.Summary}}</p>
</details>
{{end -}}
{{if .Formatted}}<div class="formatted{{if .Reflow}} reflow{{end}}">{{.Formatted}}</div>{{else}}
<div class="message">{{if .Plain}}{{.Plain}}{{else if .English}}(No plain text to display){{else}}（没有可显示的纯文本内容）{{end}}</div>
{{end}}
</article>
</main>
{{if .Images.Nonce}}<script nonce="{{.Images.Nonce}}">
// Fetch the same sanitized page the initial load button would return.
// Keep the article readable and its scroll position intact while waiting.
(async () => {
  const form = document.querySelector('.reader-images')
  const load = form.querySelector('button[hidden]')
  const job = new AbortController()
  form.addEventListener('submit', () => job.abort())
  try {
    const response = await fetch(location.pathname, {
      method: 'POST', body: new URLSearchParams({images: load.value}), signal: job.signal
    })
    if (!response.ok) throw new Error()
    const page = new DOMParser().parseFromString(await response.text(), 'text/html')
    if (job.signal.aborted) return
    document.querySelector('.formatted').replaceWith(page.querySelector('.formatted'))
    form.replaceWith(page.querySelector('.reader-images'))
  } catch {
    if (job.signal.aborted) return
    form.querySelector('span').textContent = document.documentElement.lang === 'en' ? 'Image loading failed' : '图片加载失败'
    load.hidden = false
  }
})()
</script>{{end}}
</body>
</html>`))

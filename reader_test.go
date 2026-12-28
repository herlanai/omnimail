package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/herlanai/omnigo"
	"golang.org/x/net/html"
)

func TestReaderTitleBarAndDragRegion(t *testing.T) {
	w := mailWindow(omnigo.WindowOptions{TitleBarStyle: omnigo.TitleBarDefault})
	if w.TitleBarStyle != omnigo.TitleBarHiddenInset || !w.WebTitleBarDrag ||
		w.TrafficLightPosition == nil || w.TrafficLightPosition.X != 18 || w.TrafficLightPosition.Y != 17 {
		t.Fatal("reader must use the shared draggable title bar and inset window controls")
	}
	page, err := readerPage(ReaderInput{Subject: "mail-subject", From: "mail-sender", To: "mail-recipient", Body: "mail-body"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	doc, err := html.Parse(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var foundDrag, foundBody bool
	var visit func(*html.Node, bool, bool)
	visit = func(n *html.Node, drag, main bool) {
		if n.Type == html.ElementNode {
			main = main || n.Data == "main"
			for _, attr := range n.Attr {
				if attr.Key == "data-omnigo-drag" {
					drag, foundDrag = true, true
				}
			}
		}
		if drag && (main || n.Type == html.TextNode && strings.Contains(n.Data, "mail-")) {
			t.Fatal("drag region overlaps the selectable message")
		}
		if main && n.Type == html.TextNode && strings.Contains(n.Data, "mail-body") {
			foundBody = true
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child, drag, main)
		}
	}
	visit(doc, false, false)
	if !foundDrag || !foundBody {
		t.Fatal("expected a drag region and a separate main containing the message body")
	}
}

func TestReaderSnapshotAndPage(t *testing.T) {
	src := ReaderInput{
		Subject: `</h1><script>alert(1)</script>`,
		From:    `<img onerror="alert(2)" src="https://example.invalid">`,
		To:      `"recipient" <reader@example.invalid>`,
		Date:    "2026-12-28",
		Body:    "First line\n\n第二段 & <a href='https://example.invalid'>link</a>\n" + strings.Repeat("正文", 30000),
		Glaze:   "celadon", Dark: true, English: true,
	}
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := readSnapshot(strings.NewReader(string(raw)))
	if err != nil || snapshot != src {
		t.Fatal("snapshot did not survive JSON transfer")
	}
	page, err := readerPage(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reader/test", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("unexpected reader response or content policy")
	}
	content := rec.Body.String()
	for _, marker := range []string{`lang="en"`, `data-cera-glaze="celadon"`, `data-dark="true"`, "<dt>From</dt>", "<dt>To</dt>", "<dt>Date</dt>"} {
		if !strings.Contains(content, marker) {
			t.Errorf("missing %q", marker)
		}
	}
	z := html.NewTokenizer(strings.NewReader(content))
	var text strings.Builder
	for {
		token := z.Next()
		if token == html.ErrorToken {
			if z.Err() != io.EOF {
				t.Fatal(z.Err())
			}
			break
		}
		switch token {
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "a", "img", "script", "iframe", "link", "object", "embed", "form":
				t.Fatalf("untrusted tag reached DOM: %s", name)
			}
		case html.TextToken:
			text.Write(z.Text())
		}
	}
	for _, value := range []string{src.Subject, src.From, src.To, src.Date, src.Body} {
		if !strings.Contains(text.String(), value) {
			t.Fatal("escaped reader text was changed or truncated")
		}
	}
}

func TestReaderSnapshotLimitsAndFallback(t *testing.T) {
	for _, value := range []string{"", "null", "[]", "{}{}", "{", strings.Repeat(" ", readerLimit) + "{}"} {
		if _, err := readSnapshot(strings.NewReader(value)); !errors.Is(err, errReader) {
			t.Fatal("invalid snapshot accepted")
		}
	}
	r, err := readSnapshot(strings.NewReader(`{"glaze":"rose\" onclick=\"oops"}`))
	if err != nil || r.Glaze != "ivory" {
		t.Fatal("unknown glaze was not normalized")
	}
	page, err := readerPage(r)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reader/test", nil))
	for _, marker := range []string{`lang="zh-CN"`, `data-cera-glaze="ivory"`, `data-dark="false"`, "无主题", "没有可显示的纯文本内容"} {
		if !strings.Contains(rec.Body.String(), marker) {
			t.Errorf("missing %q", marker)
		}
	}
}

// Run just the pipe protocol in a child test executable. No desktop, server,
// mailbox, workspace file or real running OmniMail process is involved.
func TestReaderPipeChild(t *testing.T) {
	if os.Getenv("OMNIMAIL_PIPE_TEST") != "1" {
		return
	}
	snapshot, err := readSnapshot(os.Stdin)
	if err != nil || snapshot.Subject != "Pipe test" || snapshot.Body != strings.Repeat("邮件\n", 50000) || !snapshot.English {
		t.Fatal("unexpected snapshot")
	}
	_, _ = os.Stdout.Write([]byte("1"))
}

func TestReaderPipe(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestReaderPipeChild$")
	cmd.Env = []string{"OMNIMAIL_PIPE_TEST=1"}
	r := ReaderInput{Subject: "Pipe test", Body: strings.Repeat("邮件\n", 50000), English: true}
	if err := startReader(t.Context(), cmd, r); err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	blocked := exec.Command(executable, "-test.run=^TestReaderPipeChild$")
	if err := startReader(cancelled, blocked, r); !errors.Is(err, errReader) || blocked.Process != nil {
		t.Fatal("canceled launch started a process")
	}
}

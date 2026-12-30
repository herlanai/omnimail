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
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/service"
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

func TestReaderUsesSavedSummary(t *testing.T) {
	m := mailbox.Message{Body: "Original message", AISummary: &mailbox.AISummary{
		Text: "Updated summary", Count: 2,
		Links: []mailbox.SummaryLink{{Phrase: "Updated", Quote: "Private evidence"}},
	}}
	for _, request := range []ReaderRequest{{}, {Summary: "Stale summary"}} {
		snapshot := readerSnapshot(request, m, service.Prefs{})
		raw, err := json.Marshal(snapshot)
		if err != nil || snapshot.Summary != m.AISummary.Text || snapshot.Body != m.Body || strings.Contains(string(raw), "Private evidence") {
			t.Fatalf("unexpected standalone reader snapshot %s: %v", raw, err)
		}
	}
}

func TestReaderSummaryBetweenHeadersAndBody(t *testing.T) {
	const summary = "Review & reply\n</p></details><script>bad()</script>"
	msg := mailbox.Message{Subject: "Trip", Body: "Plain message", RichBody: "<p>Formatted message</p>"}
	for _, tc := range []struct {
		request ReaderRequest
		label   string
		body    string
	}{
		{ReaderRequest{Summary: summary, Plain: true}, "AI 摘要", "Plain message"},
		{ReaderRequest{Summary: summary, English: true, Reflow: true}, "AI summary", "Formatted message"},
		{ReaderRequest{Summary: " \n "}, "", "Formatted message"},
	} {
		r := readerSnapshot(tc.request, msg, service.Prefs{Dark: tc.request.English})
		if r.Body != msg.Body || (!tc.request.Plain && r.RichBody != msg.RichBody) {
			t.Fatal("summary changed message content")
		}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := readSnapshot(strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		page, err := readerPage(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reader/test", nil))
		content := rec.Body.String()
		headers, rest, ok := strings.Cut(content, "<hr>")
		if !ok || !strings.Contains(headers, "</dl>") || strings.Contains(headers, "<details") {
			t.Fatal("summary must follow the message headers and divider")
		}
		panel, body, ok := strings.Cut(rest, `<div class="`)
		if !ok || !strings.Contains(body, tc.body) || strings.Contains(body, "Review") {
			t.Fatal("expected the original message after the summary")
		}
		if tc.label == "" {
			if strings.Contains(content, "<details") || strings.Contains(string(raw), `"summary"`) {
				t.Fatal("empty summary created a panel or crossed the pipe")
			}
			continue
		}
		for _, want := range []string{`<details class="ai-summary" open>`, tc.label + "</summary>", html.EscapeString(summary), "</details>"} {
			if !strings.Contains(panel, want) {
				t.Errorf("missing summary content %q between the divider and the message", want)
			}
		}
		if strings.Contains(content, "<script") || strings.Count(content, "</details>") != 1 {
			t.Fatal("summary escaped its text container")
		}
	}
}

const readerPixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+cCisAAAAASUVORK5CYII="

func TestReaderPreservesSanitizedLayout(t *testing.T) {
	const source = `<table role="presentation" width="600" bgcolor="#eee"><tr>
	<td width="180" style="background:#193557;color:white;padding:12px">Weekly</td>
	<td style="text-align:center"><img alt="cover" src="` + readerPixel + `"></td></tr></table>`
	const untrusted = `<script>bad()</script><iframe src="https://bad.invalid/"></iframe>
	<a href="javascript:bad()">Read</a><img src="https://bad.invalid/track" onerror="bad()">
	<div style="background-image:url(https://bad.invalid)">Thanks</div>`
	m := mailbox.Message{
		HTML: source + untrusted, Body: "Plain fallback", Bcc: "hidden@example.invalid",
		Attachments: []mailbox.Attachment{{Name: "private.bin", Data: "YWJj"}},
	}
	snapshot := readerSnapshot(ReaderRequest{}, m, service.Prefs{Dark: true})
	raw, err := json.Marshal(snapshot)
	if err != nil || !strings.Contains(snapshot.RichBody, "Weekly") ||
		strings.Contains(string(raw), "bad.invalid") || strings.Contains(string(raw), "hidden@example.invalid") || strings.Contains(string(raw), "private.bin") {
		t.Fatal("local draft snapshot exposed private data or lost the formatted body")
	}
	// A reader process cannot assume it received an authentic parent snapshot.
	snapshot.RichBody += untrusted
	page, err := readerPage(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reader/test", nil))
	policy := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "default-src 'none'") || !strings.Contains(policy, "img-src data:;") || strings.Contains(policy, "script-src") {
		t.Fatalf("unexpected reader resource policy %q", policy)
	}
	content := rec.Body.String()
	for _, want := range []string{`data-dark="true"`, `<table role="presentation"`, "width:600px", "width:180px", "background-color:#193557", "color:white", "text-align:center", "padding:12px", "Weekly", readerPixel} {
		if !strings.Contains(content, want) {
			t.Errorf("missing formatted content %q", want)
		}
	}
	for _, reject := range []string{"Plain fallback", "bad.invalid", "bad()", "<script", "<iframe", "onerror", "javascript:"} {
		if strings.Contains(content, reject) {
			t.Errorf("unexpected reader content %q", reject)
		}
	}
}

func TestReaderReflowKeepsContentAndDataTables(t *testing.T) {
	m := mailbox.Message{Body: "Plain fallback", RichBody: `<table role="presentation" bgcolor="#193557" width="600">
	<tr><td width="200" style="color:white;font-family:serif;border:2px solid #eee;padding:42px">
	<h1 style="font-size:38px">Weekly &amp; more</h1><ol><li dir="rtl">First</li></ol>
	<img src="` + readerPixel + `" alt="cover" width="400"></td><td>
	<table role="table"><tr><th colspan="2">Prices</th></tr><tr><td>Item</td><td>42</td></tr></table>
	</td></tr></table>`}
	snapshot := readerSnapshot(ReaderRequest{Reflow: true}, m, service.Prefs{Dark: true})
	snapshot.RichBody += `<img src="https://bad.invalid/track"><script>bad()</script>`
	fragment := string(readerFragment(snapshot))
	for _, want := range []string{`<table role="presentation" class="stack">`, "<h1>Weekly &amp; more</h1>", `<ol><li dir="rtl">First</li></ol>`, readerPixel, `alt="cover"`, `<table role="table">`, `<th colspan="2">Prices</th>`, "<td>Item</td><td>42</td>"} {
		if !strings.Contains(fragment, want) {
			t.Errorf("reflow lost %q", want)
		}
	}
	for _, reject := range []string{"style=", "width=", "height=", "#193557", "bad.invalid", "bad()", "<script"} {
		if strings.Contains(fragment, reject) {
			t.Errorf("unexpected reflow content %q", reject)
		}
	}
	page, err := readerPage(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reader/test", nil))
	if !strings.Contains(rec.Body.String(), `class="formatted reflow"`) || strings.Contains(rec.Body.String(), m.Body) {
		t.Fatal("expected formatted reflow instead of plain text")
	}
	original := readerFragment(readerSnapshot(ReaderRequest{}, m, service.Prefs{}))
	if !strings.Contains(string(original), "background-color:#193557") {
		t.Fatal("reflow modified the original layout")
	}
}

func TestReaderReflowRemovesNewsletterGutters(t *testing.T) {
	const source = `<table role="presentation" width="600">` +
		`<tr><td>&nbsp;</td><td><br></td><td>&zwnj;</td></tr>` +
		`<tr><td>&#8203;</td><td><h1>Weekly news</h1><p>Read on</p></td>` +
		`<td><table role="presentation"><tr><td>&nbsp;</td></tr></table></td></tr></table>`
	fragment := string(readerFragment(ReaderInput{RichBody: source, Reflow: true}))
	want := `<table role="presentation" class="stack"><tbody><tr><td><h1>Weekly news</h1><p>Read on</p></td></tr></tbody></table>`
	if fragment != want {
		t.Errorf("unexpected newsletter layout: %s", fragment)
	}
	original := string(readerFragment(ReaderInput{RichBody: source}))
	if strings.Count(original, "<td>") != 7 || !strings.Contains(original, "width:600px") {
		t.Errorf("original newsletter layout changed: %s", original)
	}

	const rows = `<tr><td></td><td>Title</td><td></td></tr><tr><td></td><td>Article</td><td></td></tr>`
	for _, role := range []string{"", ` role="presentation"`, ` role="table"`} {
		source := "<table" + role + ">" + rows + "</table>"
		fragment := string(readerFragment(ReaderInput{RichBody: source, Reflow: true}))
		if role == ` role="table"` {
			if !strings.Contains(fragment, rows) || strings.Contains(fragment, "stack") {
				t.Errorf("semantic table changed: %s", fragment)
			}
		} else if !strings.Contains(fragment, `class="stack"`) || !strings.Contains(fragment, `<tr><td>Title</td></tr><tr><td>Article</td></tr>`) {
			t.Errorf("center column did not expand: %s", fragment)
		}
	}
}

func TestReaderReflowTrimsOnlySharedEmptyGridEdges(t *testing.T) {
	const source = `<table role="presentation">` +
		`<tr><td></td><td>&nbsp;</td><td></td><td></td></tr>` +
		`<tr><td></td><td>Departure</td><td>Arrival</td><td></td></tr>` +
		`<tr><td></td><td></td><td>12:05</td><td></td></tr></table>`
	fragment := string(readerFragment(ReaderInput{RichBody: source, Reflow: true}))
	want := `<table role="presentation"><tbody><tr><td>Departure</td><td>Arrival</td></tr><tr><td></td><td>12:05</td></tr></tbody></table>`
	if fragment != want {
		t.Errorf("grid lost alignment or retained gutters: %s", fragment)
	}
}

func TestReaderReflowKeepsNonTextCells(t *testing.T) {
	const source = `<table role="presentation"><tr><td><hr></td><td><img src="` + readerPixel +
		`"></td><td><table role="table"><tr><td></td></tr></table></td></tr></table>`
	fragment := string(readerFragment(ReaderInput{RichBody: source, Reflow: true}))
	if !strings.Contains(fragment, "<hr") || !strings.Contains(fragment, readerPixel) || !strings.Contains(fragment, `<table role="table">`) {
		t.Errorf("non-text content removed: %s", fragment)
	}
}

func TestReaderReflowKeepsRepeatedColumnsAligned(t *testing.T) {
	source := `<table><tr><td height="150">&nbsp;</td></tr><tr><td>
	<table role="presentation" bgcolor="#888">
	<tr><td colspan="3">Flight</td></tr>
	<tr><td rowspan="2">Today</td><td>Departure</td><td>Arrival</td></tr>
	<tr><td></td><td>12:05</td></tr>
	</table></td></tr></table>`
	fragment := string(readerFragment(ReaderInput{RichBody: source, Reflow: true}))
	for _, want := range []string{
		`<table class="stack"><tbody><tr><td>`, `<table role="presentation">`,
		`<td colspan="3">Flight</td>`, `<td rowspan="2">Today</td><td>Departure</td><td>Arrival</td>`,
		`<tr><td></td><td>12:05</td></tr>`,
	} {
		if !strings.Contains(fragment, want) {
			t.Errorf("missing table markup %q in %s", want, fragment)
		}
	}
	if strings.Contains(fragment, "style=") || strings.Count(fragment, "<tr>") != 4 {
		t.Fatal("legacy wrapper retained styles or a blank spacer row")
	}
}

func TestReaderPlainChoiceAndUnsafeFragmentFallback(t *testing.T) {
	m := mailbox.Message{RichBody: "<p>Rich text</p>", Body: "Plain & safe"}
	r := readerSnapshot(ReaderRequest{Plain: true, Reflow: true}, m, service.Prefs{})
	if r.RichBody != "" || r.Reflow || r.Body != m.Body {
		t.Fatal("plain-text choice was ignored")
	}
	if readerSnapshot(ReaderRequest{}, m, service.Prefs{}).RichBody != m.RichBody {
		t.Fatal("missing cached formatted message")
	}
	for _, rich := range []string{"", `<script>bad()</script>`} {
		r.RichBody = rich
		page, err := readerPage(r)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reader/test", nil))
		if !strings.Contains(rec.Body.String(), `<div class="message">Plain &amp; safe</div>`) || strings.Contains(rec.Body.String(), "bad()") {
			t.Fatal("missing escaped text fallback")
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

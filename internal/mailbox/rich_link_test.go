package mailbox

import (
	"strings"
	"testing"
)

func TestReaderWebLinks(t *testing.T) {
	for _, raw := range []string{
		"https://example.invalid/stats?day=1&lang=zh#chart", "HTTP://example.invalid:8080/",
		"https://邮件.example/统计", "http://[2001:db8::1]/", "https://example.invalid/a%20b",
	} {
		if !IsWebLink(raw) {
			t.Errorf("rejected %q", raw)
		}
	}
	for _, raw := range []string{
		"", "#local", "/path", "../stats", "//example.invalid", "http:", "https:example.invalid", "https:///path",
		"mailto:user@example.invalid", "file:///private/example", "javascript:alert(1)", "data:text/html,hello",
		"https://user@example.invalid", "https://user:password@example.invalid", "https://@example.invalid",
		"https://:80/", "http://[bogus]/", "https://example.invalid:65536", "http://example.invalid:0/",
		"https://example.invalid/a b", "https://example.invalid/a\nb", "https://example.invalid/a\\b",
		"https://example.invalid/\u202emalicious", "https://example.invalid/" + strings.Repeat("a", 8192),
	} {
		if IsWebLink(raw) {
			t.Errorf("accepted unsafe link %.80q", raw)
		}
	}
}

func TestReaderLinkSanitization(t *testing.T) {
	const source = `<a id="unrelated" href="https://example.invalid/report?x=1&amp;y=2#chart"
		target="_blank" ping="https://tracker.invalid" download onmouseover="unsafe()"
		style="color:#123456;padding:12px"><b>查看统计</b></a>
		<a href="#%E7%BB%9F%E8%AE%A1">TOC</a><h2 id="统计">Report</h2>
		<a href="#details">Details</a><a name="details"></a><p id="details">Duplicate target</p>
		<a href="j&#x61;vascript:unsafe()">Unsafe scheme</a><a href="//tracker.invalid">Relative</a>
		<a href="mailto:user@example.invalid">Mail</a><a href="https://user@tracker.invalid">Credentials</a>
		<a href="#malformed%xx">Malformed</a><img src="https://tracker.invalid/pixel" width="1" height="1">`
	got := SafeHTML(source)
	for _, part := range []string{
		`<a href="https://example.invalid/report?x=1&amp;y=2#chart"`, "color:#123456", "padding:12px",
		`<b>查看统计</b></a>`, `href="#%E7%BB%9F%E8%AE%A1"`, `data-reader-anchor="统计"`, `href="#details"`,
		"Unsafe scheme", "Relative", "Mail", "Credentials", "Malformed",
	} {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in %s", part, got)
		}
	}
	for _, forbidden := range []string{"unsafe()", "tracker.invalid", "mailto:", "malformed%", " id=", " name=", "onmouseover", "ping=", "download", "target="} {
		if strings.Contains(got, forbidden) {
			t.Errorf("leaked %q in %s", forbidden, got)
		}
	}
	if strings.Count(got, `data-reader-anchor="details"`) != 1 || strings.Count(got, "<a ") != 3 || SafeHTML(got) != got {
		t.Fatalf("unsafe or unstable links: %s", got)
	}
	var message Message
	message.parseContent([]byte("Content-Type: text/html; charset=utf-8\r\n\r\n"+source), true)
	if message.RichBody != got || !strings.Contains(message.Body, "查看统计") || strings.Contains(message.Body, "example.invalid") {
		t.Fatal("MIME reader lost a link or exposed its destination as plain message content")
	}
}

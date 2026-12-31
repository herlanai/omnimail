package mailbox

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestNewsletterHiddenPreviews(t *testing.T) {
	const source = `<div style="DISPLAY: none !important">Hidden <strong>preheader</strong></div>
	<span hidden>Hidden preview</span>
	<p class="Header preheader">Hidden class</p>
	<div id="mcnPreviewText">Hidden template</div>
	<div style="max-height: 0px;overflow: hidden">Hidden clipped preview</div>
	<div style="visibility:hidden">Hidden copy</div>
	<div style="opacity: 0">Hidden pixels</div>
	<table role="none" width="720"><tr><td style="overflow:hidden;font-size:0">
	<table role="presentation"><tr><td><h1>Weekly report</h1><p>The only summary.</p></td></tr></table>
	<table role="table"><tr><th>Week</th><td>27</td></tr></table>
	</td></tr></table>`
	got := SafeHTML(source)
	if strings.Contains(got, "Hidden") || strings.Count(got, `role="presentation"`) != 2 ||
		!strings.Contains(got, `role="table"`) || !strings.Contains(got, "Weekly report") || SafeHTML(got) != got {
		t.Fatalf("wrong newsletter markup: %q", got)
	}
	var m Message
	m.parseContent([]byte("Content-Type: text/html; charset=utf-8\r\n\r\n"+source), true)
	if m.RichBody != got || strings.Contains(m.Body, "Hidden") || !strings.Contains(m.Body, "The only summary.") {
		t.Fatalf("wrong plain alternative: %q", m.Body)
	}
}

func TestReadOnlyHTML(t *testing.T) {
	source := `<!doctype html><html><head><base href="https://remote.invalid/"><style>@import "secret"</style></head>
	<body onload="secret()">
	<h2 id="id" class="title" style="font-size:24px; color:#926d49;position:fixed">A &amp; B</h2>
	<table background="https://remote.invalid/track" style="border-collapse:collapse">
	<tr><td colspan="2" bgcolor="#f8f4e8" align="center">Total</td></tr></table>
	<ol><li dir="rtl"><b>First</b></li></ol>
	<a href="javascript:secret()" target="_blank" ping="//remote.invalid">Read</a>
	<img src="//cdn.example.org/photo" srcset="//remote.invalid/1" onerror="secret()" alt="Photo &amp; map">
	<div style="background:url(https://remote.invalid);color:var(--hidden);border-image:url(x);font-weight:700">Safe</div>
	<script>secret()</script><svg><foreignObject><p>secret</p></foreignObject></svg>
	<iframe srcdoc="secret"></iframe><object data="secret"></object><video src="secret"></video>
	<form action="secret"><input value="secret"><button>secret</button></form>
	<template><p>secret</p></template>
	<p data-omnigo-drag="true">&lt;img src=x&gt;</p></body></html>`
	got := SafeHTML(source)
	for _, fragment := range []string{"font-size:24px", "color:#926d49", "A &amp; B", "<table", `colspan="2"`, "background-color:#f8f4e8",
		"text-align:center", `<ol><li dir="rtl"><b>First</b>`, "Read", "Photo &amp; map", "font-weight:700", "&lt;img src=x&gt;"} {
		if !strings.Contains(got, fragment) {
			t.Errorf("lost %q in %s", fragment, got)
		}
	}
	for _, forbidden := range []string{"secret", "remote.invalid", "cdn.example.org", "position", "href=", `src="`, "srcset=", "<img", "<form", "<script", "url(", "var(", "onload", "onerror", "data-omnigo", "class="} {
		if strings.Contains(got, forbidden) {
			t.Errorf("unsafe %q in %s", forbidden, got)
		}
	}
	if got != SafeHTML(got) {
		t.Fatal("sanitizing a saved fragment changed it")
	}
	var m Message
	m.parseContent([]byte("Content-Type: text/html; charset=utf-8\r\n\r\n"+source), true)
	want := strings.Replace(got, "Photo &amp; map", `<img data-reader-image="https://cdn.example.org/photo" alt="Photo &amp; map">`, 1)
	if m.RichBody != want || SafeHTML(want) != want || !strings.Contains(m.Body, "Photo & map") || strings.Contains(m.Body, "secret") {
		t.Fatalf("plain fallback does not match visible HTML: %q", m.Body)
	}
}

func TestReadOnlyImageLimits(t *testing.T) {
	for _, src := range []string{
		"https://remote.invalid/track", "file:///private/image.png", "cid:missing",
		"data:image/svg+xml;base64,PHN2Zy8+", "data:image/gif;base64,R0lGODlh", "data:image/png;base64,not-valid",
	} {
		got := SafeHTML(`<img src="` + src + `" alt="&lt;Photo&gt;">`)
		if got != "&lt;Photo&gt;" {
			t.Fatalf("unsafe or unavailable image: %s", got)
		}
	}
	if got := SafeHTML(`<img src="` + pixelPNG + `" alt="x" width="120" onload="test">`); got != `<img src="`+pixelPNG+`" alt="x" width="120">` {
		t.Fatalf("valid image lost or attributes not filtered: %q", got)
	}
	data, err := base64.StdEncoding.DecodeString(strings.Split(pixelPNG, ",")[1])
	if err != nil {
		t.Fatal(err)
	}
	var resources relatedImages
	resources.add("photo", "", append(data, make([]byte, inlineBytes/2)...))
	source := `<img src="cid:photo"><img src="cid:photo" alt="limit">`
	if got := cleanRichBody(source, resources, true); strings.Count(got, "<img") != 1 || !strings.HasSuffix(got, "limit") {
		t.Fatal("reusing a CID evaded the decoded image budget")
	}
	for _, source := range []string{"<script>empty</script>", strings.Repeat("x", richLimit+1), strings.Repeat("<br>", 32002) + "end"} {
		if SafeHTML(source) != "" {
			t.Fatal("expected plain text fallback")
		}
	}
}

func TestMIMERichAlternativesAndCID(t *testing.T) {
	raw := "From: sender@example.org\r\nContent-Type: multipart/alternative; boundary=outer\r\n\r\n" +
		"--outer\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nPlain alternative\r\n" +
		"--outer\r\nContent-Type: multipart/related; boundary=inner\r\n\r\n" +
		"--inner\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		`<h1>Formatted</h1><img src="cid:photo%40example"><img src="https://cdn.example.org/fallback" data-src="image001.png"><img src="https://cdn.example.org/header" onload="secret()"><script>secret</script>` + "\r\n" +
		"--inner\r\nContent-Type: application/octet-stream\r\nContent-ID: <photo@example>\r\nContent-Location: image001.png\r\nContent-Disposition: inline\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		strings.Split(pixelPNG, ",")[1] + "\r\n--inner--\r\n--outer--\r\n"
	for _, protocol := range []string{"imap", "pop3"} {
		t.Run(protocol, func(t *testing.T) {
			var m Message
			if protocol == "imap" {
				m.parseContent([]byte(raw), true)
			} else {
				m.parsePOP([]byte(raw))
			}
			if m.Body != "Plain alternative" || m.HTML != "" || m.Warning != "" || len(m.Attachments) != 0 ||
				!strings.Contains(m.RichBody, "<h1>Formatted</h1>") || strings.Count(m.RichBody, pixelPNG) != 2 ||
				!strings.Contains(m.RichBody, `<img data-reader-image="https://cdn.example.org/header" alt="">`) ||
				strings.Contains(m.RichBody, "fallback") || strings.Contains(m.RichBody, `src="https`) || strings.Contains(m.RichBody, "secret") {
				t.Fatalf("incorrect HTML alternative or embedded image resolution: %+v", m)
			}
		})
	}
	var preview Message
	preview.parseContent([]byte(raw), false)
	if preview.Body != "Plain alternative" || preview.RichBody != "" {
		t.Fatal("preview decoded full HTML")
	}
}

func TestInboundNewsletterImageSources(t *testing.T) {
	source := `<img src="https://cdn.example.org/a?x=1&amp;y=2" width="600" alt="A &amp; B" onerror="run()" style="border-radius:10px;position:fixed">
	<img data-src="//cdn.example.org/b" alt="Hero">
	<img src="about:blank" data-original="http://cdn.example.org/c">
	<img src="` + pixelPNG + `" data-lazy-src="https://cdn.example.org/d">
	<img srcset="https://cdn.example.org/e 1x, https://cdn.example.org/ignored 2x">
	<picture><source srcset="//cdn.example.org/f 300w"><img alt="Footer"></picture>`
	var m Message
	m.parseContent([]byte("Content-Type: text/html; charset=utf-8\r\n\r\n"+source), true)
	got := m.RichBody
	for _, part := range []string{
		`<img data-reader-image="https://cdn.example.org/a?x=1&amp;y=2" alt="A &amp; B" width="600" style="border-radius:10px;">`,
		`data-reader-image="https://cdn.example.org/b"`, `data-reader-image="http://cdn.example.org/c"`,
		`data-reader-image="https://cdn.example.org/d"`, `data-reader-image="https://cdn.example.org/e"`,
		`data-reader-image="https://cdn.example.org/f"`,
	} {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in %s", part, got)
		}
	}
	for _, forbidden := range []string{"src=", "srcset=", "data-original", "onerror", "position", "ignored", "<source", "picture"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("unexpected %q in %s", forbidden, got)
		}
	}
	if strings.Count(got, "<img") != 6 || SafeHTML(got) != got || strings.Contains(m.Body, "cdn.example.org") ||
		!strings.Contains(m.Body, "A & B") || !strings.Contains(m.Body, "Footer") {
		t.Fatalf("unstable rich or plain image fallback %q / %q", got, m.Body)
	}
}

func TestReaderImageSafetyAndBounds(t *testing.T) {
	const rejected = `<style>.dot { width:1px; height:1px }</style>
	<img class="dot" src="https://cdn.example.org/pixel">
	<img width="1" height="1" src="https://cdn.example.org/open">
	<img style="max-height:0" src="https://cdn.example.org/off">
	<p hidden><img data-src="https://cdn.example.org/hidden"></p>
	<img src=""><img src="javascript:alert(1)"><img src="http://127.0.0.1/a">
	<img src="//test@example.org/a"><img data-src="https://cdn.example.org:8443/x">
	<img data-reader-image="http://localhost/test" alt="Blocked">`
	for _, inbound := range []bool{true, false} {
		if got := cleanRichBody(rejected, relatedImages{}, inbound); strings.TrimSpace(got) != "Blocked" {
			t.Errorf("unsafe or empty image survived: %q", got)
		}
	}
	const raw = `<img src="//cdn.example.org/photo" alt="Photo">`
	got := cleanRichBody(strings.Repeat(raw, 33), relatedImages{}, true)
	if strings.Count(got, "data-reader-image=") != 32 || !strings.HasSuffix(got, ">Photo") || SafeHTML(got) != got {
		t.Fatalf("remote image count or alt fallback incorrect: %s", got)
	}
	if got := cleanRichBody(`<img src="https://cdn.example.org/hero">`, relatedImages{}, true); got != `<img data-reader-image="https://cdn.example.org/hero" alt="">` {
		t.Fatalf("image-only message lost: %q", got)
	}
}

func TestNewsletterLayoutAndPalette(t *testing.T) {
	const source = `<html><head><style>
	body { background: #eeeeee; font-family: 'Helvetica Neue', Arial, sans-serif }
	/* Desktop newsletter. */
	.issue, .card { max-width: 640px; background-color: #fff }
	.masthead { background: #124590; color: white; padding:20px }
	#lead { color: #f7f9ff; font-size: 28px; line-height: 36px }
	.hidden {display:none!important}
	@media (max-width: 480px) { .masthead {background: red} }
	</style></head><body bgcolor="#ccc" text="#222">
	<div class="hidden">hidden preview</div>
	<table role="presentation" class="issue" width="100%" align="center" cellpadding="10" cellspacing="0">
	<tr><td id="lead" class="masthead" style="color:#fcfcfc!important" width="60%" valign="top">News</td>
	<td height="24" style="border-bottom:1px solid #aaa;padding-right:14px">
	<table><tr><th>Amount</th><td>$12</td></tr></table></td></tr></table></body></html>`
	got := SafeHTML(source)
	for _, want := range []string{
		`<div style="background-color:#ccc;color:#222;background-color:#eeeeee;font-family:helvetica neue,arial,sans-serif;">`,
		`width:100%;margin-left:auto;margin-right:auto;border-spacing:0px;max-width:640px;background-color:#fff;`,
		`padding:10px;width:60%;vertical-align:top;background-color:#124590;color:white;padding:20px;color:#f7f9ff;font-size:28px;line-height:36px;color:#fcfcfc;`,
		`padding:10px;height:24px;border-bottom:1px solid #aaa;padding-right:14px;`,
		`<th>Amount</th><td>$12</td>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "hidden preview") || strings.Contains(got, "background-color:red") || SafeHTML(got) != got {
		t.Fatalf("wrong visible content or unstable markup: %q", got)
	}
}

func TestNewsletterCSSIsLocalAndBounded(t *testing.T) {
	const source = `<style>
	@font-face {font-family:myfont;src:url(https://remote.invalid/font)}
	.banner { background:url(https://remote.invalid/image);color:#124590;position:fixed;z-index:1000 }
	.banner p {display:none}
	.banner::before {content:"external"}
	</style><style media="print">.banner{color:red}</style>
	<div class="banner" style="font-family: myfont,Georgia;max-width:9999px;height:800vh;margin-top:-50px">
	<p id="notice">Visible text</p>
	<table cellpadding="url(https://remote.invalid)"><tr><td style="border-top:var(--foo)">A</td></tr></table>
	</div>`
	got := SafeHTML(source)
	if !strings.Contains(got, `<div style="color:#124590;font-family:georgia;">`) || !strings.Contains(got, "Visible text") {
		t.Fatalf("missing visible content: %s", got)
	}
	for _, forbidden := range []string{"url(", "var(", "myfont", "remote.invalid", "position", "external", "9999", "800vh", "-50px", "class=", "id=", "<style"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("unsafe %q in %q", forbidden, got)
		}
	}
	oversized := "<style>" + strings.Repeat(".a{color:red}", 6000) + "</style><p class=a>Body</p>"
	if SafeHTML(oversized) != "<p>Body</p>" {
		t.Error("oversized CSS should fall back to unstyled content")
	}
}

func TestOriginalReaderButtonStyle(t *testing.T) {
	const html = `<style>.cta{display:inline-block; background:#6246ed; border-radius:999px}</style>
<a class="cta" href="https://example.org/stats?ref=mail&amp;id=21" style="color:#fff;padding:10px 18px;font-weight:550;font-size:15.5px;line-height:1.5em;text-decoration:none;position:fixed;z-index:99">查看统计</a>`
	got := SafeHTML(html)
	for _, want := range []string{`href="https://example.org/stats?ref=mail&amp;id=21"`, "display:inline-block;", "border-radius:999px;", "padding:10px 18px;", "font-weight:550;", "font-size:15.5px;", "line-height:1.5em;", "text-decoration:none;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "position:") || strings.Contains(got, "z-index:") || SafeHTML(got) != got {
		t.Fatalf("unsafe or unstable button: %s", got)
	}
}

func TestOriginalColumnWidths(t *testing.T) {
	got := SafeHTML(`<table><colgroup><col width="50%"><col span="2" style="width:25%"></colgroup><tr><td>A</td><td>B</td><td>C</td></tr></table>`)
	if !strings.Contains(got, `<colgroup><col style="width:50%;"><col span="2" style="width:25%;"></colgroup>`) || SafeHTML(got) != got {
		t.Fatalf("lost table column widths: %s", got)
	}
}

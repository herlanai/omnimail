package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/service"
	"golang.org/x/net/html"
)

func TestOpenMailLink(t *testing.T) {
	const dest = "https://example.invalid/stats?user=demo&week=1#chart"
	var opened []string
	open := func(_ context.Context, raw string) error {
		opened = append(opened, raw)
		return nil
	}
	for _, raw := range []string{"#chart", "//example.invalid", "mailto:user@example.invalid", "file:///tmp/mail", "javascript:unsafe()", "https://user@example.invalid"} {
		if got := openMailLinkWith(t.Context(), raw, open); got.Error == "" {
			t.Errorf("accepted %q", raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := openMailLinkWith(ctx, dest, open); got.Error == "" || len(opened) != 0 {
		t.Fatal("a rejected request launched a browser")
	}
	if got := openMailLinkWith(t.Context(), dest, open); got.Error != "" || len(opened) != 1 || opened[0] != dest {
		t.Fatalf("wrong destination: %v, %+v", opened, got)
	}
	failed := openMailLinkWith(t.Context(), dest, func(context.Context, string) error { return errors.New(dest) })
	if failed.Error == "" || strings.Contains(failed.Error, dest) {
		t.Fatal("opener error missing or leaked a private destination")
	}
}

func TestReaderFormattedURLs(t *testing.T) {
	links := readerLinks{}
	markup := readerFragment(ReaderInput{RichBody: `<p>https://example.invalid/a and https://example.invalid/b.</p>
		<code>https://example.invalid/code</code><pre>https://example.invalid/pre</pre>
		<a href="https://example.invalid/real"><span>https://example.invalid/label</span></a>`})
	got := string(links.formatted(markup))
	if len(links) != 3 || strings.Count(got, "<button ") != 3 ||
		!strings.Contains(got, ">https://example.invalid/a</button> and ") ||
		!strings.Contains(got, ">https://example.invalid/b</button>.") ||
		!strings.Contains(got, `title="https://example.invalid/real"><span>https://example.invalid/label</span>`) {
		t.Fatalf("bare URLs disrupted an existing anchor, code sample or adjacent text: %s", got)
	}
}

func TestReaderLinksRequireActivation(t *testing.T) {
	const dest = "https://example.invalid/report?x=1&y=2#chart"
	const rich = `<a href="https://example.invalid/report?x=1&amp;y=2#chart" style="padding:12px"><b>查看统计</b></a>
		<a href="#%E7%BB%9F%E8%AE%A1">Contents</a>
		<table role="presentation"><tr><td><a name="统计"></a></td></tr><tr><td>Report</td></tr></table>
		<form action="https://tracker.invalid"><input autofocus></form><a href="javascript:bad()">Unsafe</a>`
	for _, tc := range []ReaderInput{
		{RichBody: rich}, {RichBody: rich, Reflow: true},
		{Body: "查看统计：" + dest + "。 <script>escaped</script> https://user@tracker.invalid"},
	} {
		var opened []string
		page, err := readerPageWith(tc, func(_ context.Context, r LinkInput) service.Status {
			opened = append(opened, r.URL)
			return service.Status{}
		})
		if err != nil {
			t.Fatal(err)
		}
		const path = "/reader/test"
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?link=0", nil))
		content := rec.Body.String()
		policy := rec.Header().Get("Content-Security-Policy")
		if len(opened) != 0 || strings.Contains(content, "<script") || strings.Contains(content, `href="http`) ||
			!strings.Contains(policy, "default-src 'none'") || !strings.Contains(policy, "form-action 'self'") ||
			!strings.Contains(content, `<form hidden id="reader-open" method="post"></form>`) {
			t.Fatal("page could navigate, execute scripts or open a destination on load")
		}
		doc, err := html.Parse(strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		var key string
		for n := range doc.Descendants() {
			if n.Type != html.ElementNode || n.Data != "button" {
				continue
			}
			attrs := make(map[string]string)
			for _, a := range n.Attr {
				attrs[a.Key] = a.Val
			}
			if key != "" || attrs["title"] != dest || attrs["role"] != "link" || attrs["form"] != "reader-open" || attrs["name"] != "link" {
				t.Fatalf("wrong activation control: %+v", attrs)
			}
			key = attrs["value"]
		}
		if key == "" || key == dest {
			t.Fatal("missing opaque link key")
		}
		if tc.RichBody != "" {
			target := readerAnchor("统计")
			if !strings.Contains(content, `href="#`+target+`"`) || !strings.Contains(content, `id="`+target+`"`) ||
				!strings.Contains(content, "<b>查看统计</b></button>") || strings.Contains(content, "tracker.invalid") ||
				strings.Contains(content, `style="padding:12px`) == tc.Reflow {
				_, article, _ := strings.Cut(content, "<hr>")
				t.Fatalf("reader lost a local anchor, nested content or link presentation: %s", article)
			}
		} else if !strings.Contains(content, `</button>。 &lt;script&gt;escaped&lt;/script&gt;`) {
			t.Fatal("plain text outside the URL was altered")
		}
		post := func(body, site string) int {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Sec-Fetch-Site", site)
			rec := httptest.NewRecorder()
			page.ServeHTTP(rec, req)
			return rec.Code
		}
		valid := "link=" + url.QueryEscape(key)
		if post(valid, "cross-site") < 400 || post("link="+url.QueryEscape(dest), "same-origin") < 400 ||
			post(valid+"&"+valid, "same-origin") < 400 || len(opened) != 0 {
			t.Fatal("the reader accepted an untrusted submission")
		}
		if post(valid, "same-origin") != http.StatusNoContent || len(opened) != 1 || opened[0] != dest {
			t.Fatalf("activation did not open the exact original URL: %v", opened)
		}
	}
}

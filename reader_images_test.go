package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/service"
)

func TestReaderRemoteImagesAutoLoadOncePerWindow(t *testing.T) {
	const first = "https://cdn.example.invalid/cover?a=1&b=2"
	const second = "https://cdn.example.invalid/footer"
	const src = `<table role="presentation"><tr><td><a href="https://example.invalid/news"><img data-reader-image="https://cdn.example.invalid/cover?a=1&amp;b=2" alt="A &amp; B" width="320"></a></td></tr>
	<tr><td><img data-reader-image="https://cdn.example.invalid/cover?a=1&amp;b=2"><img data-reader-image="` + second + `" alt="Footer"></td></tr></table>
	<img data-reader-image="file:///private/file"><script nonce="forged">run()</script><img src="` + readerPixel + `">`
	const path = "/reader/test"
	keyFor := regexp.MustCompile(`name="images" value="([^"]+)"`)
	nonceFor := regexp.MustCompile(`<script nonce="([^"]+)">`)
	for _, reflow := range []bool{false, true} {
		var mu sync.Mutex
		calls := map[string]int{}
		fetch := func(ctx context.Context, raw string) (string, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("unbounded download")
			}
			mu.Lock()
			defer mu.Unlock()
			calls[raw]++
			if raw == second && calls[raw] == 1 {
				return "", errors.New("upstream private error")
			}
			return readerPixel, nil
		}
		page, err := readerPageWithImages(ReaderInput{RichBody: src, Reflow: reflow, English: reflow}, nil, fetch)
		if err != nil {
			t.Fatal(err)
		}
		read := func(count int, auto bool) (string, []string) {
			t.Helper()
			rec := httptest.NewRecorder()
			page.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			body := rec.Body.String()
			header, _, _ := strings.Cut(body, "</header>")
			more := "更多操作"
			if reflow {
				more = "More actions"
			}
			if !strings.Contains(header, `popovertarget="reader-actions" aria-label="`+more+`"`) ||
				!strings.Contains(header, `id="reader-actions" popover="auto"`) ||
				!strings.Contains(header, `<form class="reader-images"`) || strings.Count(body, `<form class="reader-images"`) != 1 {
				t.Fatal("image controls should appear only in the header popover")
			}
			policy := rec.Header().Get("Content-Security-Policy")
			if !strings.Contains(policy, "img-src data:;") ||
				strings.Contains(body, "cdn.example.invalid") || strings.Contains(body, "private") ||
				!strings.Contains(body, `class="reader-link"`) || !strings.Contains(body, "A &amp; B") ||
				strings.Contains(body, "forged") || strings.Count(body, readerPixel) != count {
				_, article, _ := strings.Cut(body, "<main>")
				t.Fatalf("unexpected reader contents: %s", article)
			}
			if auto {
				nonce := nonceFor.FindStringSubmatch(body)
				if len(nonce) != 2 || strings.Count(body, "<script") != 1 || !strings.Contains(body, "fetch(location.pathname") ||
					!strings.Contains(policy, "script-src 'nonce-"+nonce[1]+"'; connect-src 'self'") {
					t.Fatal("missing or unrestricted automatic image loader")
				}
			} else if strings.Contains(body, "<script") || strings.Contains(policy, "script-src") {
				t.Fatal("image loader ran again after the first display")
			}
			var keys []string
			for _, match := range keyFor.FindAllStringSubmatch(body, -1) {
				keys = append(keys, match[1])
			}
			return body, keys
		}
		post := func(body string, crossSite bool) int {
			req := httptest.NewRequest("POST", path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if crossSite {
				req.Header.Set("Sec-Fetch-Site", "cross-site")
			}
			rec := httptest.NewRecorder()
			page.ServeHTTP(rec, req)
			if rec.Code == http.StatusSeeOther && rec.Header().Get("Location") != path {
				t.Fatal("download redirected outside the reader")
			}
			return rec.Code
		}
		body, keys := read(1, true)
		if len(keys) != 2 || !strings.Contains(body, "正在加载图片") && !strings.Contains(body, "Loading images") {
			t.Fatal("missing initial download or hide action")
		}
		key := "images=" + keys[0]
		if post(key, true) < 400 || post(key+"&"+key, false) < 400 || post("images="+url.QueryEscape(first), false) < 400 ||
			post(key+"&url="+url.QueryEscape(second), false) < 400 || len(calls) != 0 {
			t.Fatal("a malformed or cross-site request loaded images")
		}
		if post(key, false) != http.StatusSeeOther || post(key, false) < 400 {
			t.Fatal("a download must require a single-use action")
		}
		body, keys = read(3, false)
		if len(keys) != 2 || !strings.Contains(body, "重试") && !strings.Contains(body, "Retry") ||
			strings.Contains(body, `width="320"`) == reflow || post("images="+keys[0], false) != http.StatusSeeOther {
			t.Fatal("partial download lost the layout or retry button")
		}
		body, keys = read(4, false)
		if len(keys) != 1 || !strings.Contains(body, "隐藏图片") && !strings.Contains(body, "Hide images") ||
			post("images="+keys[0], false) != http.StatusSeeOther {
			t.Fatal("cannot hide downloaded images")
		}
		body, keys = read(1, false)
		if len(keys) != 1 || !strings.Contains(body, "加载图片") && !strings.Contains(body, "Load images") ||
			post("images="+keys[0], false) != http.StatusSeeOther {
			t.Fatal("cannot show previously loaded images")
		}
		read(4, false)
		if len(calls) != 2 || calls[first] != 1 || calls[second] != 2 {
			t.Fatalf("incorrect downloads, including retries: %v", calls)
		}
	}
}

func TestReaderSkipsImageMenuWithoutExternalImages(t *testing.T) {
	for _, rich := range []string{"", "<p>Body</p>", `<img src="` + readerPixel + `">`} {
		page, err := readerPage(ReaderInput{RichBody: rich, Body: "Plain text"})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, httptest.NewRequest("GET", "/reader/test", nil))
		if strings.Contains(rec.Body.String(), "reader-actions") || strings.Contains(rec.Body.String(), "reader-images") {
			t.Fatal("a message with no external images should have no image menu")
		}
	}
}

func TestReaderDraftImagesNeverAutoLoad(t *testing.T) {
	const raw = `<img data-reader-image="https://cdn.example.invalid/cover" alt="Photo">`
	for _, msg := range []mailbox.Message{{Folder: "drafts", RichBody: raw}, {HTML: raw}} {
		page, err := readerPage(readerSnapshot(ReaderRequest{}, msg, service.Prefs{}))
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, httptest.NewRequest("GET", "/reader/draft", nil))
		if strings.Contains(rec.Body.String(), "<script") || strings.Contains(rec.Header().Get("Content-Security-Policy"), "connect-src") {
			t.Fatal("local editor content must not automatically fetch remote images")
		}
	}
}

func TestReaderHideDuringAutomaticDownload(t *testing.T) {
	const src = `<p>Ready</p><img data-reader-image="https://cdn.example.invalid/cover">`
	const path = "/reader/test"
	started := make(chan struct{})
	page, err := readerPageWithImages(ReaderInput{RichBody: src}, nil, func(ctx context.Context, raw string) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func() string {
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Body.String()
	}
	post := func(ctx context.Context, key string) int {
		req := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader("images="+key))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, req)
		return rec.Code
	}
	body := get()
	keys := regexp.MustCompile(`name="images" value="([^"]+)"`).FindAllStringSubmatch(body, -1)
	if len(keys) != 2 || !strings.Contains(body, "<p>Ready</p>") {
		t.Fatal("initial page should be readable before downloading images")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- post(ctx, keys[0][1]) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("image request did not start")
	}
	cancel()
	if <-done != http.StatusSeeOther || post(t.Context(), keys[1][1]) != http.StatusSeeOther {
		t.Fatal("a cancelled download must not invalidate the initial hide action")
	}
	if body := get(); strings.Contains(body, "<script") || !strings.Contains(body, "加载图片") {
		t.Fatal("hiding must remain in effect after the request finishes")
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnigo/omniweb"
	"github.com/herlanai/omnimail/internal/service"
)

func writingHost(t *testing.T, handler http.HandlerFunc) (*service.Service, *httptest.Server) {
	t.Helper()
	model := httptest.NewServer(handler)
	t.Cleanup(model.Close)
	s, err := service.New(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := service.ConfigureInput{URL: model.URL + "/v1", Name: "test"}
	if status := s.Configure(t.Context(), cfg); status.Error != "" {
		t.Fatal(status.Error)
	}
	b := register(t.Context(), s)
	t.Cleanup(b.events.Close)
	h, err := omniweb.NewHTTP(b.web, omniweb.HTTPOptions{
		Host: "local.test", Origins: []string{"http://local.test"}, Events: b.events, Streams: b.streams,
	})
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(h)
	t.Cleanup(host.Close)
	return s, host
}

type writingFrame struct {
	omniweb.Response
	Kind string
	Data string
}

// Separate WebViews may independently choose the same RPC id.
func writingRequest(t *testing.T, ctx context.Context, host *httptest.Server, endpoint, method string, params any) func(string) writingFrame {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	t.Cleanup(cancel)
	body, err := json.Marshal(map[string]any{"v": 1, "id": "1", "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", host.URL+omniweb.Prefix+endpoint, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "local.test"
	req.Header.Set("Origin", "http://local.test")
	req.Header.Set("Content-Type", "application/json")
	res, err := host.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != 200 {
		t.Fatal(res.Status)
	}
	decoder := json.NewDecoder(res.Body)
	return func(kind string) writingFrame {
		t.Helper()
		var frame writingFrame
		if err := decoder.Decode(&frame); err != nil {
			t.Fatalf("reading %s frame: %v", kind, err)
		}
		if frame.ID != "1" || frame.Error != nil || frame.Kind != kind {
			t.Fatalf("expected %s, got %s (%v)", kind, frame.Kind, frame.Error)
		}
		return frame
	}
}

func TestWritingStreamsSeparateConcurrentPreviewsAndFinalResults(t *testing.T) {
	// Force a split inside a multi-byte rune. Escaping this whole string as a
	// single JSON value would exceed OmniWeb's 256 KiB limit.
	large := strings.Repeat("&", (32<<10)-1) + "星" + strings.Repeat("&", 12000)
	const first = `{"subject":"Call","body":"周五`
	const last = `方便吗？"}`
	release := make(chan struct{})
	s, host := writingHost(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool
			Tools  []any
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Stream {
			t.Error("expected streaming completion")
			return
		}
		if len(req.Tools) == 0 {
			// A model that only returns JSON still produces a bounded preview.
			fmt.Fprintf(w, `{"choices":[{"message":{"content":"%s"},"finish_reason":"stop"}]}`, large)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q,"reasoning_content":"private"}}]}`+"\n\n", first)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n", last)
	})
	ctx := t.Context()
	before := s.State(ctx, struct{}{})
	chat := writingRequest(t, ctx, host, "stream", "mail.chat", service.ChatInput{
		Email: "lin@example.com", Text: "Write to xia@example.com about a call on Friday.",
	})
	chat("ready")
	if chat("value").Data != first {
		t.Fatal("missing initial draft text or leaked reasoning")
	}
	edit := writingRequest(t, ctx, host, "stream", "mail.writing", service.WritingInput{Mode: "polish", Body: "hello"})
	edit("ready")
	if edit("value").Data+edit("value").Data != large {
		t.Fatal("preview was corrupted, truncated or included a different request")
	}
	edit("end")
	var result service.WritingResult
	if json.Unmarshal(edit("result").Result, &result) != nil || result.Error != "" || result.Body != large {
		t.Fatal("writing result did not match the preview")
	}
	if !reflect.DeepEqual(before, s.State(ctx, struct{}{})) {
		t.Fatal("partial output changed mailbox or history")
	}
	close(release)
	if chat("value").Data != last {
		t.Fatal("draft stream mixed in other preview text")
	}
	chat("end")
	var saved service.Result
	if json.Unmarshal(chat("result").Result, &saved) != nil || saved.Error != "" || saved.Chat == nil ||
		!saved.Chat.Saved || saved.Chat.Draft == nil || saved.Chat.Draft.Body != "周五方便吗？" {
		t.Fatal("finalized draft was not committed")
	}
}

func TestWritingStreamMatchesUnaryErrorsAfterTruncatedOutput(t *testing.T) {
	_, host := writingHost(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
	})
	req := service.WritingInput{Mode: "polish", Body: "hello"}
	stream := writingRequest(t, t.Context(), host, "stream", "mail.writing", req)
	stream("ready")
	if stream("value").Data != "partial" {
		t.Fatal("missing preview")
	}
	stream("end")
	final := stream("result").Result
	unary := writingRequest(t, t.Context(), host, "call", "mail.writing", req)
	var result service.WritingResult
	if !bytes.Equal(final, unary("").Result) || json.Unmarshal(final, &result) != nil ||
		result.Body != "" || result.Error == "" || strings.Contains(result.Error, "partial") {
		t.Fatal("truncated preview survived as final text or changed the service error")
	}
}

func TestWritingStreamCancellationDoesNotCommit(t *testing.T) {
	stopped := make(chan struct{})
	s, host := writingHost(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(stopped)
	})
	before := s.State(t.Context(), struct{}{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	chat := writingRequest(t, ctx, host, "stream", "mail.chat", service.ChatInput{
		Email: "lin@example.com", Text: "Write to xia@example.com about a call on Friday.",
	})
	chat("ready")
	chat("value")
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("model request outlived the canceled preview")
	}
	host.Close()
	if !reflect.DeepEqual(before, s.State(t.Context(), struct{}{})) {
		t.Fatal("canceled stream changed the mailbox or history")
	}
}

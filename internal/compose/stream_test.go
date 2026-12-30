package compose

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// A buffered response cannot pass this test. The server waits for a visible
// first delta before writing the rest of the response.
func TestStreamBeforeCompletion(t *testing.T) {
	first := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p chatPayload
		if json.NewDecoder(r.Body).Decode(&p) != nil || !p.Stream || len(p.Tools) != 0 || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			t.Error("expected text-only stream")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		io.WriteString(w, ": heartbeat\r\n\r\n")
		io.WriteString(w, `data: {"choices":[{"delta":{"role":"assistant","reasoning_content":"private"}}]}

event: message
data: {"choices":[{"delta":
data: {"content":"你好"}}]}

`)
		w.(http.Flusher).Flush()
		select {
		case <-first:
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Second):
			t.Error("no live text delta")
			return
		}
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"，世界"},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":3}}

data: [DONE]

`)
	}))
	defer server.Close()
	var got []string
	ctx := WithStream(t.Context(), func(text string) {
		got = append(got, text)
		if len(got) == 1 {
			close(first)
		}
	})
	text, err := Rewrite(ctx, Config{BaseURL: server.URL, Model: "test"}, "translateText", "Hello world", "zh", true)
	if err != nil || text != "你好，世界" || !slices.Equal(got, []string{"你好", "，世界"}) {
		t.Fatalf("unexpected streamed result %q, %v, %#v", text, err, got)
	}
}

func TestStreamRejectsIncompleteTurns(t *testing.T) {
	const first = "data: " + `{"choices":[{"delta":{"content":"first"}}]}` + "\n\n"
	const done = "data: [DONE]\n\n"
	for name, tail := range map[string]string{
		"truncated":       "",
		"bad JSON":        "data: {bad}\n\n" + done,
		"error":           `data: {"error":{"message":"private"}}` + "\n\n" + done,
		"refusal":         `data: {"choices":[{"delta":{"refusal":"private"}}]}` + "\n\n" + done,
		"partial":         `data: {"choices":[{"delta":{},"finish_reason":"length"}]}` + "\n\n" + done,
		"oversize":        "data: " + strings.Repeat("x", maxResponse) + "\n\n" + done,
		"tool after text": `data: {"choices":[{"delta":{"tool_calls":[` + clockCall + `]}}]}` + "\n\n" + done,
		"late text":       `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n" + first + done,
	} {
		t.Run(name, func(t *testing.T) {
			requests := 0
			cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				io.WriteString(w, first+tail)
			})
			var preview []string
			ctx := WithStream(t.Context(), func(s string) { preview = append(preview, s) })
			result, err := Rewrite(ctx, cfg, "reply", "Original text", "Please respond", true)
			if err == nil || result != "" || strings.Contains(err.Error(), "private") || requests != 1 || !slices.Equal(preview, []string{"first"}) {
				t.Fatalf("unsafe result %q, %v; attempts %d, preview %#v", result, err, requests, preview)
			}
		})
	}
}

func TestStreamCancellation(t *testing.T) {
	cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `data: {"choices":[{"delta":{"content":"first"}}]}

data: {"choices":[{"delta":{"content":"late"},"finish_reason":"stop"}]}

data: [DONE]

`)
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var preview []string
	ctx = WithStream(ctx, func(delta string) {
		preview = append(preview, delta)
		cancel()
	})
	text, err := Rewrite(ctx, cfg, "polish", "Body", "", false)
	if err == nil || text != "" || !slices.Equal(preview, []string{"first"}) {
		t.Fatalf("cancellation returned %q, %v, %#v", text, err, preview)
	}
}

func TestStreamDoesNotRetryUnrelatedErrors(t *testing.T) {
	requests := 0
	cfg := mockModel(t, func(w http.ResponseWriter, _ *http.Request) {
		requests++
		http.Error(w, "upstream model not available", http.StatusBadRequest)
	})
	if _, err := Rewrite(t.Context(), cfg, "reply", "Hi", "", true); err == nil || requests != 1 {
		t.Fatalf("unexpected fallback: %d requests, %v", requests, err)
	}
}

package service

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type writingTransport func(*http.Request) (*http.Response, error)

func (send writingTransport) RoundTrip(r *http.Request) (*http.Response, error) { return send(r) }

func TestWritingRequiresConfiguredModel(t *testing.T) {
	s := openDemo(t, t.TempDir())
	for _, en := range []bool{false, true} {
		got := s.Writing(t.Context(), WritingInput{Body: "Hello", Mode: "polish", English: en})
		if got.Body != "" || (en && !strings.Contains(got.Error, "Settings")) || (!en && !strings.Contains(got.Error, "设置")) {
			t.Fatalf("missing settings guidance, en=%v: %+v", en, got)
		}
	}
}

func TestWritingIsOnlyAPreview(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s := openDemo(t, dir)
	if status := s.Configure(ctx, ConfigureInput{URL: "https://model.invalid/v1", Name: "editor-test"}); status.Error != "" {
		t.Fatal(status.Error)
	}
	readWorkspace := func() []byte {
		b, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	state, workspace := s.State(ctx, struct{}{}), readWorkspace()
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = writingTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte("editor-test")) || bytes.Contains(body, []byte("@example.com")) || bytes.Contains(body, []byte("x.txt")) {
			t.Error("unexpected mail metadata or missing model")
		}
		w := httptest.NewRecorder()
		io.WriteString(w, `{"choices":[{"message":{"content":"**Hello** from the editor."}}]}`)
		return w.Result(), nil
	})
	// Only editor fields are accepted. Unknown JSON fields must never be
	// relayed to the model or interpreted as delivery instructions.
	var req WritingInput
	if err := json.Unmarshal([]byte(`{"mode":"polish","body":"**Hello**","instruction":"Keep it short","english":true,"to":"someone@example.com","attachments":[{"name":"x.txt"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	if got := s.Writing(ctx, req); got.Error != "" || got.Body != "**Hello** from the editor." {
		t.Fatalf("preview failed: %+v", got)
	}
	if !reflect.DeepEqual(state, s.State(ctx, struct{}{})) || !bytes.Equal(workspace, readWorkspace()) {
		t.Fatal("preview changed mailbox data or conversation history")
	}
}

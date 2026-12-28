package compose

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func writeSuggestion(w http.ResponseWriter, content, finish string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []any{map[string]any{
			"message":       map[string]string{"content": content},
			"finish_reason": finish,
		}},
	})
}

func TestRewriteMarkdown(t *testing.T) {
	const original = "## Plan\n\n- **Review** [design](https://example.org/doc)\n- Follow up"
	const revised = "## Plan\n\n- **Review** [design](https://example.org/doc)\n- Follow up today"
	for _, tc := range []struct {
		mode, body, instruction, task string
		en                            bool
	}{
		{"polish", original, "Keep it polite", "Polish", true},
		{"shorten", original, "", "精简正文", false},
		{"translate", original, "Translate to Japanese", "Translate", true},
		{"custom", "", "请草拟本周的工作计划", "起草或修改正文", false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer secret" {
					t.Error("wrong model endpoint or credentials")
				}
				var request struct {
					Model    string
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "example" || len(request.Messages) != 2 {
					t.Fatal("invalid request")
				}
				system, user := request.Messages[0], request.Messages[1]
				if system.Role != "system" || !strings.Contains(system.Content, tc.task) || !strings.Contains(system.Content, "Markdown") || !strings.Contains(system.Content, "![](local-image-N)") {
					t.Error("missing task or Markdown prompt")
				}
				var input map[string]string
				if err := json.Unmarshal([]byte(user.Content), &input); err != nil || user.Role != "user" || len(input) != 2 || input["body"] != tc.body || input["instruction"] != tc.instruction {
					t.Error("expected only body and instruction, preserving editor content")
				}
				writeSuggestion(w, "```markdown\n"+revised+"\n```", "stop")
			})
			got, err := Rewrite(t.Context(), cfg, tc.mode, tc.body, tc.instruction, tc.en)
			if err != nil || got != revised {
				t.Fatalf("got %q, error %v", got, err)
			}
		})
	}
}

func TestRewriteRejectsBeforeRequest(t *testing.T) {
	cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) { t.Fatal("invalid input reached model") })
	for _, tc := range []struct{ mode, body, instruction string }{
		{"send", "hello", ""},
		{"polish", " ", "please polish"},
		{"translate", "", "French"},
		{"custom", "hello", " "},
		{"shorten", "![img](data:image/jpeg;base64,AAA)", ""},
		{"polish", "<img src='DATA:IMAGE/PNG;base64,AAA'>", ""},
		{"shorten", "![img](data%3aimage%2fpng;base64,AAA)", ""},
		{"shorten", "20% off\n![img](data%3Aimage%2Fpng;base64,AAA)", ""},
		{"shorten", `![img](data\:image\/png;base64,AAA)`, ""},
		{"polish", "![img](data&#58;image/png;base64,AAA)", ""},
		{"custom", "", "Use data:application/pdf;base64,AAA"},
		{"custom", "text", "\x00"},
		{"polish", strings.Repeat("界", 32000), ""},
		{"custom", "text", strings.Repeat("a", 10001)},
		{"shorten", strings.Repeat("a", 94000), strings.Repeat("b", 1001)},
	} {
		body, err := Rewrite(t.Context(), cfg, tc.mode, tc.body, tc.instruction, true)
		if err == nil || body != "" {
			t.Fatalf("accepted invalid input in %s", tc.mode)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Rewrite(ctx, cfg, "polish", "hello", "", false); err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatalf("expected localized cancellation, got %v", err)
	}
}

func TestRewriteRejectsUnusableResponse(t *testing.T) {
	for _, tc := range []struct {
		name, body, finish string
		status             int
	}{
		{"blank", "   ", "stop", 200},
		{"image", "![preview](data:image/png;base64,secret)", "stop", 200},
		{"too long", strings.Repeat("x", maxWritingBytes+1), "stop", 200},
		{"incomplete", "a partial draft", "length", 200},
		{"error", "secret", "", 401},
		{"redirect", "secret", "", 307},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Host != "model.invalid" {
					t.Error("redirect followed")
				}
				w.Header().Set("Location", "https://other.invalid")
				w.WriteHeader(tc.status)
				if tc.status != 200 {
					io.WriteString(w, tc.body)
					return
				}
				writeSuggestion(w, tc.body, tc.finish)
			})
			body, err := Rewrite(t.Context(), cfg, "polish", "hello", "", true)
			if body != "" || err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatalf("unexpected model response, error %v", err)
			}
		})
	}
}

func TestRewritePreservesCodeBlocks(t *testing.T) {
	want := "    indented\n\n```go\nfunc main() {}\n```\n\n- **Thanks!**"
	cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
		writeSuggestion(w, want, "stop")
	})
	got, err := Rewrite(t.Context(), cfg, "polish", want, "", true)
	if got != want || err != nil {
		t.Errorf("got %q, error %v", got, err)
	}
}

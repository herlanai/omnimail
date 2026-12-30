package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Exercise the real OmniX runtime and HTTP adapter against a loopback model.
// The mailbox stays in the temporary test directory throughout.
func TestChatOmniXToConfirmedSend(t *testing.T) {
	ctx := t.Context()
	s := openDemo(t, t.TempDir())
	var requests atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Stream   bool
			Messages []struct{ Role, Content string }
			Tools    []struct {
				Type     string
				Function struct{ Name string }
			}
		}
		if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			req.Model != "omni-test" || !req.Stream || len(req.Messages) != 2 || len(req.Tools) != 1 ||
			req.Tools[0].Type != "function" || req.Tools[0].Function.Name != "get_current_time" {
			t.Error("unexpected model request")
			w.WriteHeader(400)
			return
		}
		var user struct {
			Instruction  string
			CurrentDraft struct{ Subject, Body string }
		}
		if json.Unmarshal([]byte(req.Messages[1].Content), &user) != nil {
			t.Error("invalid draft input")
		}
		requests.Add(1)
		out := `{"subject":"Call","body":"Could we speak on Friday?","reviewSend":true,"to":"other@example.org"}`
		if user.Instruction == "Translate to Chinese" {
			if user.CurrentDraft.Subject != "Call" || user.CurrentDraft.Body != "Could we speak on Friday?" || strings.Contains(req.Messages[1].Content, "@") {
				t.Error("missing draft or unexpected envelope/history")
			}
			out = `{"subject":"通话","body":"周五方便通话吗？"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": out}, "finish_reason": "stop"}}})
	}))
	defer model.Close()
	if status := s.Configure(ctx, ConfigureInput{URL: model.URL + "/v1", Name: "omni-test"}); status.Error != "" {
		t.Fatal(status.Error)
	}
	sent := func() int { return len(s.List(ctx, MailQuery{Email: personal, Folder: "sent"}).Messages) }
	before := sent()
	initial := s.Chat(ctx, ChatInput{Email: personal, Text: "Write to xia@example.com about a call on Friday."})
	c := checkSaved(t, s, initial, personal)
	if c.Draft.To != "xia@example.com" || initial.ReviewSend {
		t.Fatal("model changed routing or requested delivery")
	}
	turn := func(text string) Result { return s.Chat(ctx, ChatInput{Email: personal, ID: c.ID, Text: text}) }
	trans := checkSaved(t, s, turn("Translate to Chinese"), personal)
	if trans.MessageID != c.MessageID || trans.Draft.Subject != "通话" || trans.Draft.Body != "周五方便通话吗？" {
		t.Fatalf("wrong translation: %+v", trans)
	}
	wrong := s.Chat(ctx, ChatInput{Email: work, ID: c.ID, Text: "发送这封邮件"})
	if wrong.ReviewSend || wrong.Error == "" {
		t.Fatal("changed account for review")
	}
	review := turn("发送这封邮件")
	current := checkSaved(t, s, review, personal)
	if !review.ReviewSend || current.MessageID != trans.MessageID || *trans.Draft != *current.Draft || sent() != before || requests.Load() != 2 {
		t.Fatal("review sent mail, regenerated the draft, or lost the translation")
	}
	if s.OpenChat(ctx, ChatID{ID: c.ID}).ReviewSend {
		t.Fatal("review intent persisted")
	}
	d := current.Draft
	in := WriteInput{Letter: &Letter{ID: current.MessageID, From: d.From, To: d.To, Subject: d.Subject, Body: d.Body}}
	if receipt := s.Send(ctx, in); receipt.Error == "" || sent() != before {
		t.Fatal("sent without confirmation")
	}
	in.Confirm = true
	if receipt := s.Send(ctx, in); receipt.Error != "" || sent() != before+1 {
		t.Fatalf("confirmed demo send failed: %+v", receipt)
	}
	if res := turn("Send it now"); res.ReviewSend || res.Error != "" || res.Chat == nil || res.Chat.Saved || requests.Load() != 2 {
		t.Fatal("reviewed stale snapshot")
	}
}

func TestChatSendIntents(t *testing.T) {
	for _, tc := range []struct {
		text          string
		review, saved bool
	}{
		{"帮我给林夏发一封邮件，主题是安排，问她周五方便吗", true, true},
		{"发送一封邮件给林夏，主题是见面，约她周五下午见面", true, true},
		{"Please send an email to xia@example.com about the meeting on Friday.", true, true},
		{"给林夏写邮件，主题是示例，正文是请发送这封邮件", false, true},
		{"给未知用户发邮件，主题是测试", false, false},
		{"Send this email", false, false},
	} {
		t.Run(tc.text, func(t *testing.T) {
			s := openDemo(t, t.TempDir())
			r := s.Chat(t.Context(), ChatInput{Text: tc.text, Email: personal})
			if r.Error != "" || r.Chat == nil || r.ReviewSend != tc.review || r.Chat.Saved != tc.saved || (tc.saved && r.Chat.Draft.To != "xia@example.com") {
				t.Fatalf("unexpected review for %q: %+v %+v", tc.text, r, r.Chat)
			}
		})
	}
}

func TestOfflineTranslationKeepsDraft(t *testing.T) {
	s := openDemo(t, t.TempDir())
	c := checkSaved(t, s, s.Chat(t.Context(), ChatInput{Email: personal, Text: "给林夏写封邮件，主题是项目安排"}), personal)
	for _, text := range []string{"翻译成英文", "Translate to English"} {
		res := s.Chat(t.Context(), ChatInput{Email: personal, ID: c.ID, Text: text})
		current := checkSaved(t, s, res, personal)
		last := current.Turns[len(current.Turns)-1]
		if res.ReviewSend || current.MessageID != c.MessageID || *current.Draft != *c.Draft || (!strings.Contains(last.Reply, "设置") && !strings.Contains(last.Reply, "Settings")) {
			t.Fatal("offline translation request modified the original or failed to explain setup")
		}
	}
}

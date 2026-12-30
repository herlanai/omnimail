package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/compose"
)

const (
	personal = "lin@example.com"
	work     = "studio@example.com"
)

func openDemo(t *testing.T, dir string) *Service {
	t.Helper()
	s, err := New(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMessageLayoutPreference(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s := openDemo(t, dir)
	prefs := s.State(ctx, struct{}{}).Prefs
	if prefs.Reflow {
		t.Fatal("expected the sender's original layout by default")
	}
	// Reflow is optional in older workspaces. Both selecting it and switching
	// back must survive a restart without resetting unrelated preferences.
	prefs.Language, prefs.Dark, prefs.ListWidth = "zh", true, 320
	for _, reflow := range []bool{true, false} {
		prefs.Reflow = reflow
		if result := s.Preferences(ctx, prefs); result.Error != "" {
			t.Fatal(result.Error)
		}
		s = openDemo(t, dir)
		if got := s.State(ctx, struct{}{}).Prefs; got != prefs {
			t.Fatalf("reopened preferences = %+v, want %+v", got, prefs)
		}
	}
}

func draftCount(t *testing.T, s *Service, email string) int {
	t.Helper()
	r := s.List(t.Context(), MailQuery{Email: email, Folder: "drafts"})
	if r.Error != "" {
		t.Fatal(r.Error)
	}
	return len(r.Messages)
}

// Verify the value in the mailbox independently from the chat transcript.
func checkSaved(t *testing.T, s *Service, r Result, email string) Chat {
	t.Helper()
	c := r.Chat
	if r.Error != "" || c == nil || c.ID == "" || !c.Saved || c.Draft == nil || c.MessageID == "" || c.Email != email || c.Draft.From != email {
		t.Fatalf("expected a saved draft for %s, got %+v, error %q", email, c, r.Error)
	}
	stored := s.Read(t.Context(), MailQuery{Email: email, Folder: "drafts", ID: c.MessageID})
	if stored.Error != "" || len(stored.Messages) != 1 {
		t.Fatalf("read draft: %+v", stored)
	}
	m := stored.Messages[0]
	if m.Folder != "drafts" || m.ID != c.MessageID || m.From != email || m.To != c.Draft.To || m.Subject != c.Draft.Subject || m.Body != c.Draft.Body {
		t.Fatalf("mailbox %+v differs from chat %+v", m, c.Draft)
	}
	return *c
}

func TestConversationAndMailboxPersistence(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s := openDemo(t, dir)
	beforeHome, beforeWork := draftCount(t, s, personal), draftCount(t, s, work)
	first := checkSaved(t, s, s.Chat(ctx, ChatInput{
		Email: personal, Text: "给陈思远写封邮件，主题是项目进度，用 studio@example.com 邮箱来写",
	}), work)
	if first.Draft.Subject != "项目进度" || first.Draft.To != "siyuan@example.com" {
		t.Fatalf("wrong envelope: %+v", first.Draft)
	}
	revised := checkSaved(t, s, s.Chat(ctx, ChatInput{
		ID: first.ID, Email: work, Text: "加一句周五前请回复",
	}), work)
	if revised.ID != first.ID || revised.MessageID != first.MessageID || !strings.Contains(revised.Draft.Body, "周五前请回复") {
		t.Fatalf("follow-up should update the same draft: %+v", revised)
	}
	if draftCount(t, s, personal) != beforeHome || draftCount(t, s, work) != beforeWork+1 {
		t.Fatal("follow-up duplicated a draft or wrote into the selected personal mailbox")
	}

	s = openDemo(t, dir)
	state := s.State(ctx, struct{}{})
	if state.Prefs.Email != work || len(state.Chats) == 0 || state.Chats[0].ID != revised.ID {
		t.Fatalf("did not remember the selected mailbox or recent chat: %+v", state)
	}
	reopened := checkSaved(t, s, s.OpenChat(ctx, ChatID{ID: first.ID}), work)
	if !reflect.DeepEqual(revised, reopened) || len(reopened.Turns) != 2 {
		t.Fatalf("reopened chat changed: %+v", reopened)
	}

	// A sender change creates a copy. The original account retains its last version.
	switched := checkSaved(t, s, s.Chat(ctx, ChatInput{
		ID: first.ID, Email: work, Text: "改用个人邮箱",
	}), personal)
	if switched.ID != first.ID || switched.MessageID == revised.MessageID || switched.Draft.Body != revised.Draft.Body || draftCount(t, s, personal) != beforeHome+1 {
		t.Fatalf("sender change should copy the draft: %+v", switched)
	}
	checkSaved(t, s, Result{Chat: &revised}, work)
	if status := s.DeleteChat(ctx, ChatID{ID: first.ID}); status.Error != "" {
		t.Fatal(status.Error)
	}
	s = openDemo(t, dir)
	if r := s.OpenChat(ctx, ChatID{ID: first.ID}); r.Chat != nil || r.Error == "" {
		t.Fatal("deleted conversation returned after reopening")
	}
	checkSaved(t, s, Result{Chat: &revised}, work)
	checkSaved(t, s, Result{Chat: &switched}, personal)
}

func TestUnknownSenderNeedsClarification(t *testing.T) {
	ctx := t.Context()
	s := openDemo(t, t.TempDir())
	beforeHome, beforeWork := draftCount(t, s, personal), draftCount(t, s, work)
	if r := s.Chat(ctx, ChatInput{Email: "missing@example.org", Text: "给林夏写封感谢信"}); r.Error == "" || r.Chat != nil {
		t.Fatal("accepted an unknown selected account")
	}
	r := s.Chat(ctx, ChatInput{Email: personal, Text: "用 missing@example.org 给林夏写封邮件，主题是设计反馈"})
	if r.Error != "" || r.Chat == nil || r.Chat.Saved || r.Chat.MessageID != "" || len(r.Chat.Turns) != 1 || r.Chat.Turns[0].Reply == "" {
		t.Fatalf("unknown sender needs clarification: %+v %s", r.Chat, r.Error)
	}
	if draftCount(t, s, personal) != beforeHome || draftCount(t, s, work) != beforeWork {
		t.Fatal("unknown sender caused a fallback write")
	}
	resolved := checkSaved(t, s, s.Chat(ctx, ChatInput{ID: r.Chat.ID, Email: personal, Text: "用工作邮箱"}), work)
	if resolved.Draft.To != "xia@example.com" || resolved.Draft.Subject != "设计反馈" {
		t.Fatalf("lost fields across clarification: %+v", resolved.Draft)
	}
}

func TestManualEditsValidateOwnershipAndContent(t *testing.T) {
	ctx := t.Context()
	s := openDemo(t, t.TempDir())
	c := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: personal, Text: "给林夏写封邮件，主题是设计反馈"}), personal)
	valid := SaveInput{ID: c.ID, MessageID: c.MessageID, Draft: *c.Draft}
	valid.Draft.Body = "这次的配色很好，请继续。"
	updated := checkSaved(t, s, s.Save(ctx, valid), personal)
	if updated.ID != c.ID || updated.MessageID != c.MessageID || *updated.Draft != valid.Draft {
		t.Fatalf("manual edit lost draft identity or content: %+v", updated)
	}
	for name, modify := range map[string]func(*SaveInput){
		"other account":     func(r *SaveInput) { r.Draft.From = work },
		"unknown account":   func(r *SaveInput) { r.Draft.From = "missing@example.org" },
		"stale edit":        func(r *SaveInput) { r.MessageID = "gone" },
		"invalid recipient": func(r *SaveInput) { r.Draft.To = "invalid@" },
		"extra header":      func(r *SaveInput) { r.Draft.Subject = "你好\r\nBcc: other@example.org" },
		"empty body":        func(r *SaveInput) { r.Draft.Body = " \n " },
		"empty subject":     func(r *SaveInput) { r.Draft.Subject = "" },
	} {
		t.Run(name, func(t *testing.T) {
			r := valid
			modify(&r)
			if out := s.Save(ctx, r); out.Error == "" || out.Chat != nil {
				t.Fatalf("accepted invalid edit %+v", r)
			}
			checkSaved(t, s, Result{Chat: &updated}, personal)
		})
	}
}

func TestFailedPersistenceDoesNotPublishDraft(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s := openDemo(t, dir)
	before := s.State(ctx, struct{}{})
	// A directory at the destination causes atomic rename to fail even as root.
	if err := os.Rename(filepath.Join(dir, "workspace.json"), filepath.Join(dir, "before.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "workspace.json"), 0700); err != nil {
		t.Fatal(err)
	}
	out := s.Chat(ctx, ChatInput{Email: personal, Text: "用工作邮箱给林夏写封邮件，主题是设计反馈"})
	if out.Error == "" || out.Chat != nil || !reflect.DeepEqual(s.State(ctx, struct{}{}), before) {
		t.Fatal("published a draft or changed state despite persistence failure")
	}
}

func TestConfiguredModelDraft(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s := openDemo(t, dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected local model request: %s %s %v", r.Method, r.URL.Path, err)
		}
		var req struct{ Model string }
		if err := json.Unmarshal(body, &req); err != nil || req.Model != "local-test" || !strings.Contains(string(body), "设计反馈") || strings.Contains(string(body), "@example.com") {
			t.Error("request omitted model/instruction or leaked address book")
		}
		content, _ := json.Marshal(compose.Draft{Subject: "设计反馈", Body: "请在本周五前提供两版配色方案。", From: "unauthorized@example.org", To: "other@example.org"})
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}})
	}))
	defer server.Close()
	if status := s.Configure(ctx, ConfigureInput{URL: server.URL + "/v1", Name: "local-test"}); status.Error != "" {
		t.Fatal(status.Error)
	}
	s = openDemo(t, dir)
	c := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: personal, Text: "用工作邮箱给林夏写封邮件，主题是设计反馈"}), work)
	if c.Draft.Body != "请在本周五前提供两版配色方案。" || c.Draft.To != "xia@example.com" {
		t.Fatalf("wrong model body or model changed recipient: %+v", c.Draft)
	}
}

func TestSharedAddressBookAndNewLetters(t *testing.T) {
	dir := t.TempDir()
	s := openDemo(t, dir)
	ctx := t.Context()
	book := ContactInput{Owner: work, Name: "李明", Email: "ming@example.org"}
	if status := s.Contact(ctx, book); status.Error != "" {
		t.Fatal(status.Error)
	}
	if status := s.Contact(ctx, book); status.Error == "" {
		t.Fatal("accepted duplicate contact")
	}
	s = openDemo(t, dir)
	prompt := "给李明写封邮件，主题是设计反馈"
	home := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: personal, Text: prompt}), personal)
	if home.Draft.To != book.Email {
		t.Fatal("personal sender did not resolve shared contact")
	}
	first := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: personal, Text: "用工作邮箱" + prompt}), work)
	if first.Draft.To != book.Email {
		t.Fatalf("wrong contact: %+v", first.Draft)
	}
	another := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: work, ID: first.ID, Text: "再给林夏写一封邮件，主题是发票，告诉她发票已经寄出"}), work)
	if another.ID == first.ID || another.MessageID == first.MessageID || !strings.Contains(another.Draft.Body, "发票已经寄出") {
		t.Fatalf("overwrote previous draft: %+v", another)
	}
	checkSaved(t, s, Result{Chat: &first}, work)
	book.Remove = true
	if status := s.Contact(ctx, book); status.Error != "" {
		t.Fatal(status.Error)
	}
	if res := s.Chat(ctx, ChatInput{Email: work, Text: prompt}); res.Chat == nil || res.Chat.Saved {
		t.Fatal("removed contact resolved")
	}
}

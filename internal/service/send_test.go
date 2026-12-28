package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnix/pkg/tools"
)

func TestSendApprovalAndPrivateReceipt(t *testing.T) {
	for _, want := range []Receipt{
		{ID: "private-id", Warning: "private-warning"},
		{Error: "private-error"},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		var call *tools.ExecContext
		calls := 0
		submit := func(ctx context.Context) Receipt {
			calls++
			call, _ = tools.ExecContextFrom(ctx)
			cancel() // A late cancellation cannot undo SMTP acceptance.
			return want
		}
		got := runSend(ctx, true, submit)
		cancel()
		if got != want || calls != 1 || call == nil {
			t.Fatal("submission did not return the original receipt exactly once through OmniX")
		}
		id := call.Request.CallID.Raw()
		if id == "" || call.Meta["allowedOnce"] != id || len(call.Request.Input) != 0 {
			t.Fatal("expected an argument-free invocation with one-time approval")
		}
		if call.Result.IsError != (want.Error != "") || call.Result.Value != nil || strings.Contains(call.Result.Error, "private") {
			t.Fatal("the tool should report only submission success or failure")
		}
		if r := runSend(t.Context(), false, submit); r.Error != "请先核对收件人并确认发送" || calls != 1 {
			t.Fatal("approval carried over to another invocation")
		}
	}
}

func TestSendCanceledUpload(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	l := sampleLetter()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	p := s.Upload(ctx, Part{Data: base64.StdEncoding.EncodeToString(b)})
	if p.Error != "" || p.Key == "" {
		t.Fatal("upload failed")
	}
	sent := func() int { return len(s.List(ctx, MailQuery{Email: personal, Folder: "sent"}).Messages) }
	before := sent()
	in := WriteInput{Upload: p.Key, Confirm: true}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if got := s.Send(stopped, in); got.Error != sendCanceled || sent() != before {
		t.Fatal("canceled upload was dispatched")
	}
	// Cancellation can also arrive after approval, before claiming the upload.
	if got := s.writeLetter(stopped, in, true); got.Error != sendCanceled || sent() != before {
		t.Fatal("canceled write proceeded after dispatch")
	}
	r := s.Send(ctx, in)
	if r.Error != "" || r.ID == "" || sent() != before+1 {
		t.Fatal("cancellation consumed the upload")
	}
	if m := readLocal(t, s, personal, "sent", r.ID); m.To != l.To || m.Body != l.Body || m.Bcc != l.Bcc {
		t.Fatal("confirmed upload changed in transit")
	}
	if got := s.Send(ctx, in); got.Error != transferError || sent() != before+1 {
		t.Fatal("upload reused after submission")
	}
}

func TestSlowSendPreservesLaterEdits(t *testing.T) {
	ctx, s := t.Context(), popService(t)
	const other = "other@demo.invalid"
	addIMAPFixture(t, s, other, "imap.demo.invalid")
	c := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: popAddress, Text: "给 reader@demo.invalid 写邮件，主题是设计稿"}), popAddress)
	l := sampleLetter()
	l.From, l.ID = popAddress, c.MessageID
	in := WriteInput{Letter: &l, Confirm: true}
	started, resume := make(chan struct{}), make(chan struct{})
	result := make(chan Receipt, 1)
	go func() {
		result <- s.writeLetterWith(ctx, in, true, func(ctx context.Context, _ mailbox.Account, m mailbox.Message) (mailbox.Message, error) {
			close(started)
			select {
			case <-resume:
			case <-ctx.Done():
				return m, ctx.Err()
			}
			m.ID, m.Folder = "sent-1", "sent"
			return m, nil
		})
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("SMTP did not start")
	}
	if !s.write.TryLock() {
		t.Fatal("SMTP blocked mailbox writes")
	}
	s.write.Unlock()
	l.Attachments[0].Name = "different-attachment.txt"
	duplicate := func(context.Context, mailbox.Account, mailbox.Message) (mailbox.Message, error) {
		return mailbox.Message{}, errors.New("another submission reached SMTP")
	}
	if out := s.writeLetterWith(ctx, in, true, duplicate); out.Error != sendingAlready {
		t.Fatal("same draft submitted twice")
	}
	next := checkSaved(t, s, s.Chat(ctx, ChatInput{ID: c.ID, Email: popAddress, Text: "加一句明天见"}), popAddress)
	if next.MessageID != c.MessageID {
		t.Fatal("expected an in-place draft edit")
	}
	prefs := s.read().Prefs
	prefs.Email = other
	if out := s.Preferences(ctx, prefs); out.Error != "" {
		t.Fatal(out.Error)
	}
	close(resume)
	if out := <-result; out.Error != "" || out.ID != "sent-1" {
		t.Fatal(out)
	}
	s = openDemo(t, s.dir)
	if s.read().Prefs != prefs {
		t.Fatal("late send changed the selected mailbox")
	}
	if got := checkSaved(t, s, s.OpenChat(ctx, ChatID{ID: c.ID}), popAddress); got.Draft.Body != next.Draft.Body {
		t.Fatal("late send removed or unlinked a newer draft")
	}
	sent := readLocal(t, s, popAddress, "sent", "sent-1")
	if sent.Body != l.Body || sent.Attachments[0].Name != sampleLetter().Attachments[0].Name {
		t.Fatal("late edits changed the submitted snapshot")
	}
}

func TestSendCleanupAndAccountReplacement(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	server := mailbox.Account{Email: popAddress, Protocol: "imap", Host: "imap.demo.invalid", Port: 993, SMTPHost: "smtp.demo.invalid"}
	save := func() {
		t.Helper()
		if out := s.storeAccount(server, "Test", accountSecret{Password: "fixture"}); out.Error != "" {
			t.Fatal(out.Error)
		}
	}
	save()
	letter := sampleLetter()
	letter.From, letter.ID = popAddress, "original"
	draft := imapFixture(popAddress, letter.ID)
	draft.Folder = "drafts"
	if err := s.changeMail(popAddress, []mailbox.Message{draft}, nil, nil); err != nil {
		t.Fatal(err)
	}
	submit := func(_ context.Context, _ mailbox.Account, m mailbox.Message) (mailbox.Message, error) {
		m.ID, m.Folder = "sent", "sent"
		return m, nil
	}
	cleanup := func(ctx context.Context, server mailbox.Account, id string) error {
		if !s.write.TryLock() {
			t.Fatal("remote draft cleanup blocked writes")
		}
		s.write.Unlock()
		if id != draft.ID || server.Email != popAddress {
			t.Fatal("cleanup targeted the wrong draft")
		}
		if out := s.Disconnect(ctx, RemoveInput{Email: popAddress}); out.Error != "" {
			t.Fatal(out.Error)
		}
		save()
		return s.changeMail(popAddress, []mailbox.Message{draft}, nil, nil)
	}
	out := s.writeWith(ctx, WriteInput{Letter: &letter, Confirm: true}, true, submit, cleanup)
	if out.ID != "sent" || out.Error != "" || out.Warning != sentAccountChanged {
		t.Fatalf("lost the SMTP acknowledgment: %+v", out)
	}
	if rows := s.read().Messages[popAddress]; len(rows) != 1 || rows[0].ID != draft.ID {
		t.Fatal("stale receipt was written to a reconnected account")
	}
}

func TestUnsavedSendDeduplicatesOnlyIdenticalRequests(t *testing.T) {
	s := popService(t)
	l := sampleLetter()
	l.From = popAddress
	in := WriteInput{Letter: &l, Confirm: true}
	calls := 0
	submit := func(_ context.Context, _ mailbox.Account, m mailbox.Message) (mailbox.Message, error) {
		calls++
		m.Folder, m.ID = "sent", "other-sent"
		return m, nil
	}
	first := s.writeLetterWith(t.Context(), in, true, func(ctx context.Context, _ mailbox.Account, m mailbox.Message) (mailbox.Message, error) {
		if out := s.writeLetterWith(ctx, in, true, submit); out.Error != sendingAlready || calls != 0 {
			t.Fatal("duplicate unsaved message reached SMTP")
		}
		l.Subject += " (revised)"
		if out := s.writeLetterWith(ctx, in, true, submit); out.Error != "" || calls != 1 {
			t.Fatalf("independent message was blocked: %+v", out)
		}
		m.Folder, m.ID = "sent", "first-sent"
		return m, nil
	})
	if first.ID != "first-sent" || first.Error != "" {
		t.Fatalf("lost the first receipt: %+v", first)
	}
}

func TestSendUnexpectedFailure(t *testing.T) {
	calls := 0
	got := runSend(t.Context(), true, func(context.Context) Receipt {
		calls++
		panic("private submission details")
	})
	if calls != 1 || got.Error != "发送结果未确认，请先在原邮箱核实，避免重复发送" {
		t.Fatal("uncertain submission was retried or internal failure details leaked")
	}
}

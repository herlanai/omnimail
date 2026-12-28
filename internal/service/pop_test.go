package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcache"
	"github.com/zalando/go-keyring"
)

const popAddress = "pop-reader@demo.invalid"

func popService(t *testing.T) *Service {
	t.Helper()
	s := letterDemo(t) // Isolated workspace and in-memory Keychain.
	server := mailbox.Account{Email: popAddress, Protocol: "pop3", Host: "pop.demo.invalid", Port: 995, SMTPHost: "smtp.demo.invalid", SMTPPort: 465}
	if res := s.storeAccount(server, "POP", accountSecret{Password: "incoming-fixture", SMTPPassword: "outgoing-fixture"}); res.Error != "" {
		t.Fatal(res.Error)
	}
	return s
}

func popLetter(n int) mailbox.Message {
	return mailbox.Message{
		ID: fmt.Sprintf("pop-%d", n), Folder: "inbox", Unread: true, Date: time.Unix(int64(n), 0),
		Subject: fmt.Sprintf("Message %d", n), From: "sender@demo.invalid", To: popAddress,
		Preview: "Preview", Body: "Private content", Attachments: []mailbox.Attachment{{Name: "note.txt", Data: "YWJj"}},
	}
}

func TestPOPLocalCache(t *testing.T) {
	ctx, s := t.Context(), popService(t)
	q := MailQuery{Email: popAddress, Folder: "inbox"}
	netErr := errors.New("offline")
	offline := func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
		return nil, netErr
	}
	if out := s.list(ctx, q, offline); out.Error != netErr.Error() || out.Warning != "" {
		t.Fatal("a first-time fetch failure needs an error")
	}
	first, second := popLetter(1), popLetter(2)
	first.Subject = strings.Repeat("长标题", 3000)
	fetch := func(_ context.Context, a mailbox.Account, known map[string]bool) ([]mailbox.Message, error) {
		if a.Email != popAddress || a.Protocol != "pop3" || a.Password != "incoming-fixture" || len(known) != 0 {
			t.Fatal("wrong POP account or initial download set")
		}
		return []mailbox.Message{second, first, first}, nil
	}
	out := s.list(ctx, q, fetch)
	if out.Error != "" || out.Warning != "" || len(out.Messages) != 2 || out.Messages[0].ID != second.ID || out.More {
		t.Fatal("wrong list ordering or duplicate UIDL")
	}
	m := out.Messages[1]
	if m.Body != "" || len(m.Attachments) != 0 || len(m.Subject) > 1500 {
		t.Fatal("list included unbounded content")
	}
	checkNoSecrets(t, s, "incoming-fixture", "outgoing-fixture", "Private content", "note.txt")
	file := mailcache.Path(s.mailRoot(), s.read().cacheOwner(popAddress))
	if stat, err := os.Stat(file); err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("private payload missing or has incorrect permissions")
	}
	action(t, s, popAddress, "inbox", first.ID, "star")
	action(t, s, popAddress, "inbox", first.ID, "subscriptions")
	action(t, s, popAddress, "inbox", second.ID, "trash")
	s = openDemo(t, s.dir)
	keyring.MockInitWithError(errors.New("locked"))
	listed(t, s, popAddress, "trash", second.ID, true)
	listed(t, s, popAddress, "subscriptions", first.ID, true)
	listed(t, s, popAddress, "starred", first.ID, true)
	read := s.Read(ctx, MailQuery{Email: popAddress, Folder: "subscriptions", ID: first.ID})
	if read.Error != "" || len(read.Messages) != 1 {
		t.Fatalf("read cached mail: %s", read.Error)
	}
	m = read.Messages[0]
	if !m.Starred || m.Unread || m.Subject != first.Subject || m.Body != first.Body || !slices.Equal(m.Attachments, first.Attachments) {
		t.Fatal("cached payload or local flags lost")
	}
	action(t, s, popAddress, "subscriptions", first.ID, "inbox")
	if cached := s.List(ctx, q); cached.Warning != popOffline || cached.Error != "" || len(cached.Messages) != 1 || cached.Messages[0].ID != first.ID {
		t.Fatal("could not list a cached inbox without Keychain access")
	}
	if result := s.Read(ctx, MailQuery{Email: personal, Folder: "inbox", ID: first.ID}); result.Error == "" {
		t.Fatal("read a different account's message")
	}
}

func TestPOPPaginationAndRecovery(t *testing.T) {
	ctx, s := t.Context(), popService(t)
	q := MailQuery{Email: popAddress, Folder: "inbox"}
	calls := 0
	fetch := func(_ context.Context, _ mailbox.Account, known map[string]bool) ([]mailbox.Message, error) {
		calls++
		if calls > 1 && (!known["pop-55"] || !known["pop-54"]) {
			t.Fatal("moved POP message not in UIDL exclusions")
		}
		var next []mailbox.Message
		for i := 55; i > 0 && len(next) < 50; i-- {
			if !known[fmt.Sprintf("pop-%d", i)] {
				next = append(next, popLetter(i))
			}
		}
		return next, nil
	}
	if out := s.list(ctx, q, fetch); out.More || len(out.Messages) != 50 {
		t.Fatal("first page should contain exactly one batch")
	}
	action(t, s, popAddress, "inbox", "pop-55", "trash")
	action(t, s, popAddress, "inbox", "pop-54", "junk")
	out := s.list(ctx, q, fetch)
	if !out.More || len(out.Messages) != 50 || out.Messages[0].ID != "pop-53" || out.Messages[49].ID != "pop-4" {
		t.Fatal("older downloads displaced newer messages")
	}
	q.Offset = 50
	if out = s.list(ctx, q, fetch); out.More || len(out.Messages) != 3 || out.Messages[0].ID != "pop-3" || calls != 2 {
		t.Fatal("second page performed a network request or returned wrong rows")
	}
	q.Offset = 0
	action(t, s, popAddress, "inbox", "pop-3", "star")
	// Simulate a migrated POP index whose old body file was lost.
	path := mailcache.Path(s.mailRoot(), s.read().cacheOwner(popAddress))
	item := summary(popLetter(3))
	item.Starred = true
	if err := s.changeMail(popAddress, []mailbox.Message{item}, []string{item.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if result := s.Read(ctx, MailQuery{Email: popAddress, Folder: "inbox", ID: "pop-3"}); result.Error != popFileError.Error() {
		t.Fatal("missing payload looked like a valid empty email")
	}
	if out = s.list(ctx, q, fetch); out.Error != "" || calls != 3 || len(s.read().Messages[popAddress]) != 55 {
		t.Fatal("failed to recover missing payload")
	}
	if m := listed(t, s, popAddress, "starred", "pop-3", true); !m.Unread {
		t.Fatal("failed read changed the read flag")
	}
	if got := s.Read(ctx, MailQuery{Email: popAddress, Folder: "starred", ID: "pop-3"}); got.Error != "" || got.Messages[0].Body != "Private content" {
		t.Fatal("recovered payload was not readable")
	}
	if got := s.Disconnect(ctx, RemoveInput{Email: popAddress}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) || len(s.read().Messages[popAddress]) != 0 {
		t.Fatal("disconnect did not remove POP files and index")
	}
}

func TestPOPConcurrentEditsAndAccountReplacement(t *testing.T) {
	ctx, s := t.Context(), popService(t)
	q := MailQuery{Email: popAddress, Folder: "inbox"}
	for _, replace := range []bool{false, true} {
		start, resume, done := make(chan struct{}), make(chan struct{}), make(chan MailResult, 1)
		fetch := func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
			close(start)
			<-resume
			return []mailbox.Message{popLetter(1)}, nil
		}
		go func() { done <- s.list(ctx, q, fetch) }()
		select {
		case <-start:
		case <-time.After(3 * time.Second):
			t.Fatal("fetch did not start")
		}
		if !s.write.TryLock() {
			close(resume)
			t.Fatal("POP network I/O blocked the service writer")
		}
		s.write.Unlock()
		if replace {
			config := s.read().Servers[popAddress]
			if got := s.Disconnect(ctx, RemoveInput{Email: popAddress}); got.Error != "" {
				t.Fatal(got.Error)
			}
			if got := s.storeAccount(config, "replacement", accountSecret{Password: "different"}); got.Error != "" {
				t.Fatal(got.Error)
			}
		} else {
			checkSaved(t, s, s.Chat(ctx, ChatInput{Email: popAddress, Text: "给 mail@demo.invalid 写封邮件，主题是同时编辑"}), popAddress)
		}
		close(resume)
		out := <-done
		if replace {
			if out.Error != missingAccount || len(s.read().Messages[popAddress]) != 0 {
				t.Fatal("stale download crossed an account replacement")
			}
		} else if out.Error != "" || len(out.Messages) != 1 || draftCount(t, s, popAddress) != 1 {
			t.Fatal("download overwrote concurrent edits")
		}
	}
}

func TestPOPChatDraftAndExplicitSMTP(t *testing.T) {
	ctx, s := t.Context(), popService(t)
	c := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: popAddress, Text: "给 reader@demo.invalid 写邮件，主题是设计稿"}), popAddress)
	c = checkSaved(t, s, s.Chat(ctx, ChatInput{Email: popAddress, ID: c.ID, Text: "加一句周五见"}), popAddress)
	if draftCount(t, s, popAddress) != 1 {
		t.Fatal("duplicated a chat draft")
	}
	action(t, s, popAddress, "drafts", c.MessageID, "star")
	l := sampleLetter()
	l.From, l.ID = popAddress, c.MessageID
	if receipt := s.Compose(ctx, WriteInput{Letter: &l}); receipt.Error != "" || receipt.ID != l.ID {
		t.Fatal(receipt)
	}
	s = openDemo(t, s.dir)
	if full := readLocal(t, s, popAddress, "drafts", l.ID); !full.Starred || full.Markdown != l.Markdown || !slices.Equal(full.Attachments, l.Attachments) {
		t.Fatal("hand-edited POP draft lost metadata or attachments")
	}
	if pending := s.Send(ctx, WriteInput{Letter: &l}); pending.Error == "" {
		t.Fatal("unconfirmed send succeeded")
	}
	in := WriteInput{Letter: &l, Confirm: true}
	calls := 0
	submit := func(_ context.Context, a mailbox.Account, m mailbox.Message) (mailbox.Message, error) {
		calls++
		if a.Protocol != "pop3" || a.Email != popAddress || a.SMTPPassword != "outgoing-fixture" || a.SMTPHost != "smtp.demo.invalid" {
			t.Fatal("wrong SMTP account")
		}
		if calls == 1 {
			return mailbox.Message{}, errors.New("mock SMTP rejection")
		}
		m.ID, m.Folder = "sent-fixture", "sent"
		return m, nil
	}
	if got := s.writeLetterWith(ctx, in, true, submit); got.Error != "mock SMTP rejection" || draftCount(t, s, popAddress) != 1 {
		t.Fatal("SMTP failure removed original draft")
	}
	if got := s.writeLetterWith(ctx, in, true, submit); got.Error != "" || got.Warning != "" || got.ID != "sent-fixture" || calls != 2 {
		t.Fatalf("SMTP acknowledgement: %+v", got)
	}
	s = openDemo(t, s.dir)
	sent := readLocal(t, s, popAddress, "sent", "sent-fixture")
	if sent.Bcc != l.Bcc || !slices.Equal(sent.Attachments, l.Attachments) || draftCount(t, s, popAddress) != 0 {
		t.Fatal("local sent copy or draft cleanup failed")
	}
	if got := s.writeLetterWith(ctx, in, true, submit); got.Error == "" || calls != 2 {
		t.Fatal("a stale request submitted the same draft twice")
	}
}

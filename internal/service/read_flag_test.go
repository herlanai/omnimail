package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func seedReadFlags(t *testing.T, s *Service, email string, ids ...string) {
	t.Helper()
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	var rows []mailbox.Message
	for _, id := range ids {
		rows = append(rows, imapFixture(email, id))
	}
	if err := s.changeMail(email, rows, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestIMAPReadFlagMergesCurrentRow(t *testing.T) {
	const email = "reader@demo.invalid"
	s, ctx := letterDemo(t), t.Context()
	m := imapFixture(email, "one")
	seedReadFlags(t, s, email, m.ID)
	var older store
	ok := func(context.Context, mailbox.Account, string, string, string) error { return nil }
	read := func(ctx context.Context, a mailbox.Account, folder, id, flag string) error {
		if a.Email != email || a.Password != "imap-fixture-secret" || folder != m.Folder || id != m.ID || flag != "read" {
			t.Fatal("incorrect IMAP flag request")
		}
		if !s.write.TryLock() {
			t.Fatal("global writer held during IMAP action")
		}
		s.write.Unlock()
		for _, action := range []string{"star", "subscriptions"} {
			if got := s.actionWith(ctx, ActionInput{email, folder, id, action}, ok); got.Error != "" {
				t.Fatal(got.Error)
			}
		}
		older = s.read()
		return nil
	}
	if got := s.actionWith(ctx, ActionInput{email, "inbox", m.ID, "read"}, read); got.Error != "" {
		t.Fatal(got.Error)
	}
	// A refresh that started just before the server acknowledged the read
	// must not restore the old unread bit.
	refresh := newSync(older, email)
	list := func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error) {
		return []mailbox.Message{m}, nil
	}
	if err := s.refreshIMAP(ctx, older, email, "inbox", list, refresh); err != nil || !refresh.stale {
		t.Fatalf("older IMAP list was not discarded: %v", err)
	}
	fail := func(context.Context, mailbox.Account, string, string, string) error { return errors.New("offline") }
	if got := s.actionWith(ctx, ActionInput{email, "subscriptions", m.ID, "unread"}, fail); got.Error != "offline" {
		t.Fatal("failed IMAP action did not report the error")
	}
	s = openDemo(t, s.dir)
	d := s.read()
	got, err := s.cachedMessage(d, email, m.ID)
	if err != nil || !d.inView(email, "subscriptions", got) || got.Unread || !got.Starred ||
		got.Body != m.Body || got.RichBody != m.RichBody || !slices.Equal(got.Attachments, m.Attachments) {
		t.Fatalf("read flag or concurrent changes not preserved in SQLite: %v", err)
	}
}

func TestIMAPReadFlagSerializesOnlySameMessage(t *testing.T) {
	const email, other = "reader@demo.invalid", "other@demo.invalid"
	s := letterDemo(t)
	seedReadFlags(t, s, email, "one", "two")
	seedReadFlags(t, s, other, "one")
	synctest.Test(t, func(t *testing.T) {
		ctx, release := t.Context(), make(chan struct{})
		first := ActionInput{email, "inbox", "one", "read"}
		last := ActionInput{email, "inbox", "one", "unread"}
		var calls []string
		apply := func(_ context.Context, a mailbox.Account, _, id, action string) error {
			if a.Email == email && id == first.ID {
				calls = append(calls, action)
				if action == "read" {
					<-release
				}
			}
			return nil
		}
		run := func(q ActionInput) {
			if got := s.actionWith(ctx, q, apply); got.Error != "" {
				t.Error(got.Error)
			}
		}
		go run(first)
		synctest.Wait()
		wait, cancel := context.WithCancel(ctx)
		canceled := make(chan Status, 1)
		go func() { canceled <- s.actionWith(wait, last, apply) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		go run(last)
		synctest.Wait()
		run(ActionInput{email, "inbox", "two", "read"})
		run(ActionInput{other, "inbox", "one", "read"})
		if !slices.Equal(calls, []string{"read"}) || len(canceled) != 1 || (<-canceled).Error == "" {
			t.Error("manual unread bypassed a pending read or cancellation failed")
		}
		close(release)
		synctest.Wait()
		if !slices.Equal(calls, []string{"read", "unread"}) {
			t.Errorf("wrong IMAP operation order: %v", calls)
		}
	})
	for _, account := range []string{email, other} {
		for _, m := range s.read().Messages[account] {
			if m.Unread != (account == email && m.ID == "one") {
				t.Fatal("incorrect final unread flag")
			}
		}
	}
}

func TestIMAPReadFlagRejectsReplacedAccount(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	seedReadFlags(t, s, email, "one")
	replace := func(context.Context, mailbox.Account, string, string, string) error {
		addIMAPFixture(t, s, email, "replacement.demo.invalid")
		return s.changeMail(email, []mailbox.Message{imapFixture(email, "one")}, nil, nil)
	}
	got := s.actionWith(t.Context(), ActionInput{email, "inbox", "one", "read"}, replace)
	if got.Error != missingAccount || !s.read().Messages[email][0].Unread {
		t.Fatal("old IMAP response applied to replacement account")
	}
}

package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/zalando/go-keyring"
)

func addIMAPFixture(t *testing.T, s *Service, email, host string) {
	t.Helper()
	a := mailbox.Account{Protocol: "imap", Email: email, Host: host, Port: 993}
	if res := s.storeAccount(a, "Test", accountSecret{Password: "imap-fixture-secret"}); res.Error != "" {
		t.Fatal(res.Error)
	}
}

func imapFixture(email, id string) mailbox.Message {
	return mailbox.Message{
		ID: id, Folder: "inbox", From: "writer@demo.invalid", To: email, Subject: "Test",
		Unread: true, Date: time.Unix(100, 0), Preview: "Summary", Full: true,
		Body: "Private text " + id, RichBody: "<b>Formatted " + id + "</b>",
		Attachments: []mailbox.Attachment{{Name: "private.txt", Data: "YWJj"}},
	}
}

func TestIMAPOfflineReaderCache(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	q := MailQuery{Email: "reader@demo.invalid", Folder: "inbox"}
	addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
	small, large := imapFixture(q.Email, "small"), imapFixture(q.Email, "large")
	large.Date = large.Date.Add(time.Minute)
	largeSummary := summary(large)
	largeSummary.Full = false
	first := s.listWith(ctx, q, nil, func(_ context.Context, a mailbox.Account, folder string, limit int, known map[string]mailbox.Message) ([]mailbox.Message, error) {
		if a.Email != q.Email || a.Password != "imap-fixture-secret" || folder != q.Folder || limit != 100 || len(known) != 0 {
			t.Fatal("wrong IMAP initial request")
		}
		return []mailbox.Message{small, largeSummary}, nil
	})
	if first.Error != "" || len(first.Messages) != 2 || first.Messages[0].ID != large.ID {
		t.Fatalf("initial list: %s", first.Error)
	}
	for _, m := range first.Messages {
		if m.Body != "" || m.RichBody != "" || len(m.Attachments) != 0 {
			t.Fatal("IMAP list exposed private detail data")
		}
	}
	reads := 0
	read := func(_ context.Context, a mailbox.Account, folder, id string) (mailbox.Message, error) {
		reads++
		if a.Email != q.Email || folder != q.Folder || id != large.ID {
			t.Fatal("full small message incurred another download")
		}
		return large, nil
	}
	check := func(got, want mailbox.Message) {
		t.Helper()
		if got.ID != want.ID || got.Body != want.Body || got.RichBody != want.RichBody ||
			!slices.Equal(got.Attachments, want.Attachments) || got.Unread != want.Unread || got.Starred != want.Starred {
			t.Fatal("missing message data or stale flags")
		}
	}
	for _, want := range []mailbox.Message{small, large, large} {
		q.ID = want.ID
		d := s.read()
		a, _ := d.account(q.Email)
		got, err := s.message(ctx, d, a, q, read)
		if err != nil {
			t.Fatal(err)
		}
		check(got, want)
	}
	if reads != 1 {
		t.Fatalf("expected one on-demand download, got %d", reads)
	}
	q.ID = ""
	large.Unread, large.Starred = false, true
	next := s.listWith(ctx, q, nil, func(_ context.Context, _ mailbox.Account, _ string, _ int, known map[string]mailbox.Message) ([]mailbox.Message, error) {
		if len(known) != 2 || known[large.ID].Preview != large.Preview || known[large.ID].Body != "" || len(known[large.ID].Attachments) != 0 {
			t.Fatal("IMAP refresh must use only cached summaries")
		}
		smallSummary := known[small.ID]
		smallSummary.Full = false
		largeSummary.Unread, largeSummary.Starred = large.Unread, large.Starred
		return []mailbox.Message{largeSummary, smallSummary}, nil
	})
	if next.Error != "" || len(next.Messages) != 2 || !next.Messages[0].Starred {
		t.Fatal("failed to update server flags")
	}
	checkNoSecrets(t, s, "imap-fixture-secret", large.Body, small.RichBody, "private.txt")
	// Reopen the SQLite files without any functioning credential provider.
	// Neither reader can use a real connection, even if a cache lookup fails.
	keyring.MockInitWithError(errors.New("locked"))
	desktop, err := New(s.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := desktop.List(ctx, q); got.Error != "" || got.Warning != imapOffline || len(got.Messages) != 2 {
		t.Fatal("offline inbox was not preserved")
	}
	q.Cached = true
	if got := desktop.List(ctx, q); got.Error != "" || got.Warning != "" || len(got.Messages) != 2 {
		t.Fatal("cache-only list attempted a refresh")
	}
	for _, want := range []mailbox.Message{small, large} {
		q.ID = want.ID
		m, _, err := desktop.Reader(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		check(m, want)
		got := desktop.Read(ctx, q)
		if got.Error != "" || len(got.Messages) != 1 {
			t.Fatal("offline detail unavailable")
		}
		check(got.Messages[0], want)
	}
	if _, _, err := s.Reader(ctx, q); err == nil {
		t.Fatal("preview enabled desktop reader")
	}
}

func TestIMAPCacheEvictionAndAccountIsolation(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	const owner, other = "first@demo.invalid", "second@demo.invalid"
	addIMAPFixture(t, s, owner, "first.demo.invalid")
	addIMAPFixture(t, s, other, "second.demo.invalid")
	one, two := imapFixture(owner, "same-id"), imapFixture(other, "same-id")
	two.Body = "Other account"
	sent := imapFixture(owner, "sent-copy")
	sent.Folder = "sent"
	for _, item := range []mailbox.Message{one, two, sent} {
		q := MailQuery{Email: item.To, Folder: item.Folder}
		result := s.listWith(ctx, q, nil, func(_ context.Context, a mailbox.Account, folder string, _ int, known map[string]mailbox.Message) ([]mailbox.Message, error) {
			if a.Email != item.To || folder != item.Folder || len(known) != 0 {
				t.Fatal("cross-account or cross-folder summary leak")
			}
			return []mailbox.Message{item}, nil
		})
		if result.Error != "" || len(result.Messages) != 1 {
			t.Fatal("unable to seed cache")
		}
	}
	q := MailQuery{Email: owner, Folder: "inbox"}
	failed := s.listWith(ctx, q, nil, func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error) {
		return nil, errors.New("offline")
	})
	if failed.Warning != imapOffline || len(failed.Messages) != 1 {
		t.Fatal("failed refresh evicted live cache")
	}
	fresh := s.listWith(ctx, q, nil, func(_ context.Context, _ mailbox.Account, _ string, _ int, known map[string]mailbox.Message) ([]mailbox.Message, error) {
		if len(known) != 1 || known[one.ID].To != owner {
			t.Fatal("wrong eviction scope")
		}
		return nil, nil
	})
	if fresh.Error != "" || fresh.Warning != "" || len(fresh.Messages) != 0 {
		t.Fatal("removed UID remains listed")
	}
	s = openDemo(t, s.dir)
	d := s.read()
	if _, err := s.cachedMessage(d, owner, one.ID); err == nil {
		t.Fatal("evicted UID remained on disk")
	}
	for _, want := range []mailbox.Message{two, sent} {
		if got, err := s.cachedMessage(d, want.To, want.ID); err != nil || got.Body != want.Body {
			t.Fatal("eviction changed another mailbox or folder")
		}
	}
	// An in-flight fetch for the old host cannot repopulate a replacement account.
	q.ID = one.ID
	a, _ := d.account(owner)
	_, err := s.message(ctx, d, a, q, func(context.Context, mailbox.Account, string, string) (mailbox.Message, error) {
		addIMAPFixture(t, s, owner, "replacement.demo.invalid")
		return one, nil
	})
	if err == nil || len(s.read().Messages[owner]) != 0 {
		t.Fatal("stale server response survived account replacement")
	}
	s = openDemo(t, s.dir)
	if len(s.read().Messages[owner]) != 0 || len(s.read().Messages[other]) != 1 {
		t.Fatal("account replacement corrupted persisted mailbox isolation")
	}
}

package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestReadFolderLocal(t *testing.T) {
	for _, email := range []string{personal, popAddress} {
		t.Run(email, func(t *testing.T) {
			ctx := t.Context()
			var s *Service
			if email == popAddress {
				s = popService(t)
			} else {
				s = openDemo(t, t.TempDir())
			}
			folder := createMailFolder(t, s, email, "Customers")
			other := createMailFolder(t, s, email, "Personal")
			var rows []mailbox.Message
			for i := range 55 {
				m := imapFixture(email, fmt.Sprintf("filed-%d", i))
				m.Starred, m.Unread = i == 0, i != 1
				rows = append(rows, m)
			}
			if err := s.changeMail(email, rows, nil, func(next *store) {
				for _, m := range rows[:53] {
					next.classify(email, m.ID, folder)
				}
				next.classify(email, rows[53].ID, other)
			}); err != nil {
				t.Fatal(err)
			}
			for _, invalid := range []ReadFolderInput{{work, folder}, {email, "drafts"}, {email, "custom-missing"}, {email, ""}} {
				if got := s.ReadFolder(ctx, invalid); got.Error == "" || got.Count != 0 {
					t.Fatalf("invalid folder %+v accepted", invalid)
				}
			}
			request := ReadFolderInput{email, folder}
			if got := s.ReadFolder(ctx, request); got.Error != "" || got.Count != 52 {
				t.Fatalf("expected all pages except already-read mail, got %+v", got)
			}
			s = openDemo(t, s.dir)
			d := s.read()
			if got := s.ReadFolder(ctx, request); got != (ReadFolderResult{}) || s.read().revision[email] != d.revision[email] {
				t.Fatal("an already-read folder caused another write")
			}
			folders := s.State(ctx, struct{}{}).Accounts[0].Folders
			if len(folders) != 2 || folders[0].Unread != 0 || folders[1].Unread != 1 {
				t.Fatalf("incorrect folder counts: %+v", folders)
			}
			for _, i := range []int{0, 52, 53, 54} {
				want := rows[i]
				m, err := s.cachedMessage(d, email, want.ID)
				if err != nil || m.Unread != (i >= 53) || m.Starred != want.Starred || m.Body != want.Body || m.RichBody != want.RichBody || !slices.Equal(m.Attachments, want.Attachments) {
					t.Fatalf("wrong content or flags for %s: %v", want.ID, err)
				}
			}
		})
	}
}

func TestReadFolderInboxUsesEntireBadgeScope(t *testing.T) {
	s, ctx := popService(t), t.Context()
	custom := createMailFolder(t, s, popAddress, "Customers")
	rows := []mailbox.Message{
		{ID: "forced", Folder: "inbox", Subject: "Flash sale", Unread: true},
		{ID: "digest", Folder: "inbox", Subject: "Newsletter", Unread: true, Starred: true},
		{ID: "offer", Folder: "inbox", Subject: "Flash sale", Unread: true},
		{ID: "filed", Folder: "inbox", Unread: true},
		{ID: "draft", Folder: "drafts", Unread: true},
		{ID: "junk", Folder: "junk", Unread: true, Starred: true},
		{ID: "sent", Folder: "sent", Unread: true, Starred: true},
	}
	for i := range 637 {
		rows = append(rows, mailbox.Message{ID: fmt.Sprintf("msg-%d", i), Folder: "inbox", Unread: true})
	}
	if err := s.changeMail(popAddress, rows, nil, func(next *store) {
		next.classify(popAddress, "forced", "inbox")
		next.classify(popAddress, "filed", custom)
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.ReadFolder(ctx, ReadFolderInput{popAddress, "inbox"}); got != (ReadFolderResult{Count: 638}) {
		t.Fatalf("inbox: %+v", got)
	}
	s = openDemo(t, s.dir)
	a := s.State(ctx, struct{}{}).Accounts[0]
	want := FolderUnread{Subscriptions: 1, Promotions: 1, Starred: 2, Sent: 1, Junk: 1}
	if a.Unread != 0 || a.UnreadByFolder != want || a.Drafts != 1 || a.Folders[0].Unread != 1 {
		t.Fatalf("inbox changed other badges: %+v", a)
	}
	if got := s.ReadFolder(ctx, ReadFolderInput{popAddress, "starred"}); got != (ReadFolderResult{Count: 2}) {
		t.Fatalf("starred: %+v", got)
	}
	if got := s.State(ctx, struct{}{}).Accounts[0].UnreadByFolder; got != (FolderUnread{Promotions: 1, Junk: 1}) {
		t.Fatalf("local stars should overlap subscriptions and sent, not junk: %+v", got)
	}
}

func TestReadFolderIMAPSource(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	rows := []mailbox.Message{
		{ID: "letter", Folder: "inbox", Unread: true, Starred: true},
		{ID: "digest", Folder: "inbox", Subject: "Newsletter", Unread: true},
		{ID: "offer", Folder: "inbox", Subject: "Flash sale", Unread: true},
		{ID: "flag", Folder: "starred", Unread: true, Starred: true},
		{ID: "sent", Folder: "sent", Unread: true},
		{ID: "trash", Folder: "trash", Unread: true},
		{ID: "junk", Folder: "junk", Unread: true},
	}
	if err := s.changeMail(email, rows, nil, nil); err != nil {
		t.Fatal(err)
	}
	views := []string{"inbox", "subscriptions", "promotions", "starred", "sent", "trash", "junk"}
	for i, view := range views {
		want := rows[i]
		mark := func(_ context.Context, server mailbox.Account, source string, ids []string) (map[string]bool, error) {
			if server.Email != email || source != want.Folder || !slices.Equal(ids, []string{want.ID}) {
				t.Fatalf("%s selected %s %v, want %s %s", view, source, ids, want.Folder, want.ID)
			}
			return map[string]bool{want.ID: true}, nil
		}
		if got := s.readFolderWith(t.Context(), ReadFolderInput{email, view}, mark); got != (ReadFolderResult{Count: 1}) {
			t.Fatalf("%s: %+v", view, got)
		}
	}
}

func seedReadFolder(t *testing.T, s *Service) ReadFolderInput {
	t.Helper()
	const email = "reader@demo.invalid"
	seedReadFlags(t, s, email, "one", "two", "outside")
	folder := createMailFolder(t, s, email, "Projects")
	if err := s.update(func(next *store) {
		next.classify(email, "one", folder)
		next.classify(email, "two", folder)
	}); err != nil {
		t.Fatal(err)
	}
	return ReadFolderInput{email, folder}
}

func TestReadFolderIMAPPartialResult(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	q := seedReadFolder(t, s)
	mark := func(ctx context.Context, server mailbox.Account, source string, ids []string) (map[string]bool, error) {
		slices.Sort(ids)
		if source != "inbox" || !slices.Equal(ids, []string{"one", "two"}) || server.Email != q.Email || server.Password != "imap-fixture-secret" {
			t.Fatal("incorrect scope or account")
		}
		if !s.write.TryLock() {
			t.Fatal("global writer held during network request")
		}
		s.write.Unlock()
		apply := func(context.Context, mailbox.Account, string, string, string) error { return nil }
		for _, action := range []string{"star", "subscriptions"} {
			if res := s.actionWith(ctx, ActionInput{q.Email, q.Folder, "one", action}, apply); res.Error != "" {
				t.Fatal(res.Error)
			}
		}
		return map[string]bool{"one": true, "outside": true}, errors.New("interrupted")
	}
	if got := s.readFolderWith(ctx, q, mark); got.Error != "interrupted" || got.Count != 1 {
		t.Fatalf("wrong partial result: %+v", got)
	}
	s = openDemo(t, s.dir)
	d := s.read()
	m, err := s.cachedMessage(d, q.Email, "one")
	if err != nil || m.Unread || !m.Starred || !d.inView(q.Email, "subscriptions", m) || len(m.Attachments) != 1 {
		t.Fatal("confirmed read lost concurrent star, filing or content", err)
	}
	for _, id := range []string{"two", "outside"} {
		if m, err := s.cachedMessage(d, q.Email, id); err != nil || !m.Unread {
			t.Fatalf("%s was not a confirmed target: %v", id, err)
		}
	}
}

func TestReadFolderIMAPQueuesWithManualFlags(t *testing.T) {
	s := letterDemo(t)
	q := seedReadFolder(t, s)
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		release := s.queueReadFlag(ctx, s.read().secretID(q.Email), "one")
		var calls []string
		mark := func(context.Context, mailbox.Account, string, []string) (map[string]bool, error) {
			calls = append(calls, "batch")
			return map[string]bool{"one": true, "two": true}, nil
		}
		go func() {
			if got := s.readFolderWith(ctx, q, mark); got.Error != "" || got.Count != 2 {
				t.Errorf("batch failed: %+v", got)
			}
		}()
		synctest.Wait()
		go func() {
			unread := func(context.Context, mailbox.Account, string, string, string) error {
				calls = append(calls, "unread")
				return nil
			}
			if res := s.actionWith(ctx, ActionInput{q.Email, q.Folder, "two", "unread"}, unread); res.Error != "" {
				t.Error(res.Error)
			}
		}()
		synctest.Wait()
		if len(calls) != 0 {
			t.Error("a later action overtook the pending read")
		}
		release()
		synctest.Wait()
		if !slices.Equal(calls, []string{"batch", "unread"}) {
			t.Errorf("unexpected operation order: %v", calls)
		}
	})
	if got := s.State(t.Context(), struct{}{}).Accounts[0].Folders[0].Unread; got != 1 {
		t.Fatalf("manual unread lost: %d", got)
	}
}

func TestReadFolderIMAPReplacedAccount(t *testing.T) {
	s := letterDemo(t)
	q := seedReadFolder(t, s)
	replace := func(context.Context, mailbox.Account, string, []string) (map[string]bool, error) {
		addIMAPFixture(t, s, q.Email, "replacement.demo.invalid")
		if err := s.changeMail(q.Email, []mailbox.Message{imapFixture(q.Email, "one")}, nil, nil); err != nil {
			t.Fatal(err)
		}
		return map[string]bool{"one": true, "two": true}, nil
	}
	got := s.readFolderWith(t.Context(), q, replace)
	m, err := s.cachedMessage(s.read(), q.Email, "one")
	if got.Error != missingAccount || got.Count != 0 || err != nil || !m.Unread {
		t.Fatal("old IMAP batch affected a replacement account")
	}
}

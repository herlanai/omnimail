package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestPOPWatchBacklog(t *testing.T) {
	s, ctx := popService(t), t.Context()
	d := s.read()
	initial := newSync(d, popAddress)
	// UIDL saw all three messages, but only one fit in the download.
	initial.popIDs = []string{"pop-3", "pop-2", "pop-1"}
	first := func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
		return []mailbox.Message{popLetter(3)}, nil
	}
	if err := s.downloadPOP(ctx, d, popAddress, first, initial); err != nil || initial.update.NewCount != 0 {
		t.Fatalf("first sync must be silent: %+v, %v", initial.update, err)
	}

	s = openDemo(t, s.dir)
	var updates []MailUpdate
	s.OnMail = func(update MailUpdate) { updates = append(updates, update) }
	seen, newsletter := popLetter(7), popLetter(6)
	seen.Unread, newsletter.From = false, "newsletter@demo.invalid"
	next := func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
		return []mailbox.Message{seen, newsletter, popLetter(5), popLetter(4), popLetter(2), popLetter(1)}, nil
	}
	for range 2 {
		if got := s.list(ctx, MailQuery{Email: popAddress, Folder: "inbox"}, next); got.Error != "" || len(got.Messages) != 6 {
			t.Fatalf("refresh failed: %s (%d messages)", got.Error, len(got.Messages))
		}
	}
	if len(updates) != 1 || updates[0].Email != popAddress || updates[0].NewCount != 2 ||
		updates[0].LatestID != "pop-5" || updates[0].Latest.ID != updates[0].LatestID ||
		updates[0].Latest.Body != "" || len(updates[0].Latest.Attachments) != 0 {
		t.Fatalf("expected one update with only the two new unread messages: %+v", updates)
	}
}

func TestNotificationOpensExactArrivalAfterRestart(t *testing.T) {
	s, ctx := popService(t), t.Context()
	q := MailQuery{Email: popAddress, Folder: "inbox"}
	var update MailUpdate
	s.OnMail = func(u MailUpdate) { update = u }
	deliver := func(messages ...mailbox.Message) {
		t.Helper()
		result := s.list(ctx, q, func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
			return messages, nil
		})
		if result.Error != "" {
			t.Fatal(result.Error)
		}
	}
	deliver(popLetter(1))
	if update.NewCount != 0 || update.NotificationID != "" || update.LatestID != "" {
		t.Fatal("unexpected alert during initial sync")
	}
	deliver(popLetter(3), popLetter(2))
	target := update.NotificationID
	if target == "" || strings.Contains(target, popAddress) || update.LatestID != "pop-3" || update.NewCount != 2 {
		t.Fatal("missing or incorrect target")
	}
	deliver(popLetter(4))
	reject := func(mailbox.Message, Prefs) error {
		t.Fatal("unexpected reader launch")
		return nil
	}
	if s.OpenNotification(ctx, target, reject) == nil {
		t.Fatal("web preview opened a desktop window")
	}
	desktop, err := New(s.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	var changes []MailUpdate
	desktop.OnMail = func(u MailUpdate) { changes = append(changes, u) }
	launchError := errors.New("failed to launch")
	if err := desktop.OpenNotification(ctx, target, func(mailbox.Message, Prefs) error {
		return launchError
	}); !errors.Is(err, launchError) || len(changes) != 0 {
		t.Fatal("failed reader changed the mailbox", err)
	}
	opened := false
	if err := desktop.OpenNotification(ctx, target, func(m mailbox.Message, p Prefs) error {
		if !m.Unread || m.ID != "pop-3" || m.To != popAddress || m.Body != popLetter(3).Body || len(changes) != 0 {
			t.Fatal("incorrect message or marked read before display")
		}
		opened = true
		return nil
	}); err != nil || !opened {
		t.Fatal("did not open the original notification", err)
	}
	if len(changes) != 1 || changes[0].Email != popAddress || changes[0].NewCount != 0 || changes[0].LatestID != "" {
		t.Fatal("expected a silent badge refresh after opening")
	}
	q.Cached = true
	rows := desktop.List(ctx, q).Messages
	if len(rows) != 4 || !rows[0].Unread || rows[1].Unread || !rows[2].Unread || !rows[3].Unread {
		t.Fatal("wrong read flags")
	}
	if res := desktop.Action(ctx, ActionInput{Email: popAddress, Folder: "inbox", ID: "pop-3", Action: "trash"}); res.Error != "" {
		t.Fatal(res.Error)
	}
	for _, stale := range []string{target, "pop-4", "mail-wrong:pop-4", update.NotificationID + "-bogus"} {
		if desktop.OpenNotification(ctx, stale, reject) == nil {
			t.Fatal("opened removed or invalid target")
		}
	}
}

func TestNotificationDoesNotFollowRecreatedAccount(t *testing.T) {
	s := popService(t)
	d := s.read()
	id := d.notificationID(popAddress, "pop-1")
	if res := s.Disconnect(t.Context(), RemoveInput{Email: popAddress}); res.Error != "" {
		t.Fatal(res.Error)
	}
	if res := s.storeAccount(d.Servers[popAddress], "Replacement", accountSecret{Password: "replacement"}); res.Error != "" {
		t.Fatal(res.Error)
	}
	m := popLetter(1)
	m.Full = true
	if err := s.changeMail(popAddress, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	s.desktop = true
	if err := s.OpenNotification(t.Context(), id, func(mailbox.Message, Prefs) error {
		t.Fatal("old notification opened the replacement mailbox")
		return nil
	}); err == nil {
		t.Fatal("accepted stale notification")
	}
}

func TestIMAPWatchCheckpoint(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	refresh := func(validity, high uint32, want int, uids ...uint32) {
		t.Helper()
		d := s.read()
		r := newSync(d, email)
		r.cursor = mailbox.InboxCursor{Validity: validity, UID: high}
		list := func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error) {
			var rows []mailbox.Message
			for _, uid := range uids {
				rows = append(rows, imapFixture(email, fmt.Sprintf("imap-%d-%032x", uid, validity)))
			}
			return rows, nil
		}
		if err := s.refreshIMAP(t.Context(), d, email, "inbox", list, r); err != nil || r.update.NewCount != want {
			t.Fatalf("UIDVALIDITY %d, UIDs %v: notified %d, want %d: %v", validity, uids, r.update.NewCount, want, err)
		}
		if want > 0 && r.update.LatestID != fmt.Sprintf("imap-%d-%032x", uids[0], validity) {
			t.Fatalf("targeted the wrong IMAP message %q", r.update.LatestID)
		}
	}
	refresh(3, 9, 0, 9, 8)
	refresh(3, 12, 2, 12, 10, 9)
	refresh(3, 0, 0) // Removing cached rows must not reset the high-water mark.
	s = openDemo(t, s.dir)
	refresh(3, 13, 1, 13, 12, 10)
	refresh(4, 15, 0, 15, 14) // UIDVALIDITY reset starts a silent baseline.
	refresh(4, 16, 1, 16, 15)
	addIMAPFixture(t, s, email, "other.demo.invalid")
	refresh(4, 20, 0, 20)
}

func TestWatchFollowsAccountChanges(t *testing.T) {
	const other = "second@demo.invalid"
	s := popService(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	type worker struct {
		ctx        context.Context
		email, key string
	}
	started, done := make(chan worker, 4), make(chan struct{})
	go func() {
		defer close(done)
		s.watch(ctx, func(ctx context.Context, email, key string) {
			select {
			case started <- worker{ctx, email, key}:
				<-ctx.Done()
			case <-ctx.Done():
			}
		})
	}()
	timeout := time.After(5 * time.Second)
	await := func(email string) context.Context {
		t.Helper()
		select {
		case w := <-started:
			if w.email != email || w.key != s.read().secretID(email) {
				t.Fatalf("unexpected worker for %s (wanted %s)", w.email, email)
			}
			return w.ctx
		case <-timeout:
			t.Fatalf("no worker for %s", email)
			return nil
		}
	}
	first := await(popAddress)
	addIMAPFixture(t, s, other, "imap.demo.invalid")
	second := await(other)
	addIMAPFixture(t, s, other, "updated.demo.invalid")
	replacement := await(other)
	if second.Err() == nil {
		t.Fatal("editing did not cancel the old worker")
	}
	if out := s.Disconnect(ctx, RemoveInput{Email: other}); out.Error != "" {
		t.Fatal(out.Error)
	}
	select {
	case <-replacement.Done():
	case <-timeout:
		t.Fatal("removed account still monitored")
	}
	if first.Err() != nil {
		t.Fatal("changes to another account interrupted the first worker")
	}
	stop()
	select {
	case <-done:
	case <-timeout:
		t.Fatal("watch did not stop")
	}
}

func TestWatchSharesRefreshPerAccount(t *testing.T) {
	s := popService(t)
	const other = "second@demo.invalid"
	addIMAPFixture(t, s, other, "imap.demo.invalid")
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		release := make(chan struct{})
		calls := 0
		slow := func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
			calls++
			<-release
			return []mailbox.Message{popLetter(1)}, nil
		}
		go func() {
			if _, err := s.syncFolder(ctx, s.read(), popAddress, "inbox", slow, nil); err != nil {
				t.Error(err)
			}
		}()
		synctest.Wait()
		manual := make(chan MailResult, 1)
		go func() { manual <- s.list(ctx, MailQuery{Email: popAddress, Folder: "inbox"}, slow) }()
		synctest.Wait()
		fast := func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error) {
			return []mailbox.Message{imapFixture(other, "other-id")}, nil
		}
		got := s.listWith(ctx, MailQuery{Email: other, Folder: "inbox"}, nil, fast)
		close(release)
		if got.Error != "" || len(got.Messages) != 1 || got.Messages[0].ID != "other-id" {
			t.Fatalf("unrelated mailbox could not refresh independently: %+v", got)
		}
		if out := <-manual; calls != 1 || out.Error != "" || len(out.Messages) != 1 || out.Messages[0].ID != "pop-1" {
			t.Fatalf("overlapping requests made %d downloads: %+v", calls, out)
		}
	})
}

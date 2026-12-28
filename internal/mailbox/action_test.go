package mailbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func seedMessage(t *testing.T, user *imapmemserver.User, folder, subject string, flags ...imap.Flag) {
	t.Helper()
	r := strings.NewReader("From: Example <test@example.org>\r\nSubject: " + subject + "\r\nMessage-ID: <" + subject + "@example.org>\r\n\r\nSample")
	if _, err := user.Append(folder, r, &imap.AppendOptions{Time: time.Now(), Flags: flags}); err != nil {
		t.Fatal(err)
	}
}

func onlyMessage(t *testing.T, a Account, folder string) Message {
	t.Helper()
	messages, err := List(t.Context(), a, folder, 10)
	if err != nil || len(messages) != 1 {
		t.Fatalf("expected one message in %s: got %d, %v", folder, len(messages), err)
	}
	return messages[0]
}

func TestMessageActionsPreserveOtherFlags(t *testing.T) {
	ctx := t.Context()
	a, user, _ := testServer(t, true)
	seedMessage(t, user, "INBOX", "sample")
	seedMessage(t, user, "垃圾邮件", "sample")
	id := onlyMessage(t, a, "inbox").ID
	if err := Action(ctx, a, "junk", id, "read"); !errors.Is(err, errStale) {
		t.Fatalf("wrong folder: %v", err)
	}
	other := a
	other.Email = "other@example.org"
	if err := Action(ctx, other, "inbox", id, "read"); !errors.Is(err, errStale) {
		t.Fatalf("wrong account: %v", err)
	}
	if err := Action(ctx, a, "inbox", id, "expunge"); !errors.Is(err, errAction) {
		t.Fatal("unexpected command accepted")
	}
	for _, tc := range []struct {
		action          string
		unread, starred bool
	}{
		{"check", true, false}, {"star", true, true}, {"read", false, true}, {"read", false, true}, {"unread", true, true},
	} {
		if err := Action(ctx, a, "inbox", id, tc.action); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		m := onlyMessage(t, a, "inbox")
		if m.ID != id || m.Unread != tc.unread || m.Starred != tc.starred {
			t.Fatalf("%s: wrong flags or ID: %+v", tc.action, m)
		}
	}
	starred := onlyMessage(t, a, "starred")
	if err := Action(ctx, a, "starred", starred.ID, "unstar"); err != nil {
		t.Fatal(err)
	}
	if err := Action(ctx, a, "starred", starred.ID, "check"); !errors.Is(err, errStale) {
		t.Fatalf("accepted stale starred view: %v", err)
	}
	if onlyMessage(t, a, "inbox").Starred || !onlyMessage(t, a, "junk").Unread {
		t.Fatal("flag mutation affected the wrong message")
	}
}

func TestUIDMoveChangesIdentity(t *testing.T) {
	ctx := t.Context()
	a, user, _ := testServerWithMove(t, true, true)
	seedMessage(t, user, "INBOX", "unrelated", imap.FlagDeleted)
	seedMessage(t, user, "INBOX", "wanted", imap.FlagFlagged)
	source := onlyMessage(t, a, "inbox")
	for _, target := range []string{"junk", "inbox", "trash", "inbox"} {
		if err := Action(ctx, a, source.Folder, source.ID, target); err != nil {
			t.Fatalf("move to %s: %v", target, err)
		}
		if err := Action(ctx, a, source.Folder, source.ID, "check"); !errors.Is(err, errStale) {
			t.Fatalf("old ID survived move to %s: %v", target, err)
		}
		next := onlyMessage(t, a, target)
		if next.Subject != source.Subject || next.ID == source.ID || !next.Starred || !next.Unread {
			t.Fatalf("wrong message after move: %+v", next)
		}
		source = next
	}
	// The unrelated message, marked for deletion in another session, must
	// still exist even though the message list intentionally hides it.
	status, err := user.Status("INBOX", &imap.StatusOptions{NumMessages: true})
	if err != nil || status.NumMessages == nil || *status.NumMessages != 2 {
		t.Fatal("UID MOVE removed an unrelated message")
	}
}

func TestMoveWithoutCapabilityPreservesOriginal(t *testing.T) {
	for _, uidPlus := range []bool{false, true} {
		a, user, _ := testServer(t, uidPlus)
		seedMessage(t, user, "INBOX", "sample")
		msg := onlyMessage(t, a, "inbox")
		if err := Action(t.Context(), a, "inbox", msg.ID, "trash"); !errors.Is(err, errNoMove) {
			t.Fatalf("missing MOVE warning: %v", err)
		}
		if onlyMessage(t, a, "inbox").ID != msg.ID {
			t.Fatal("source changed")
		}
		if items, err := List(t.Context(), a, "trash", 10); err != nil || len(items) != 0 {
			t.Fatal("unexpected destination copy")
		}
	}
}

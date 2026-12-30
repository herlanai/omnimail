package mailbox

import (
	"fmt"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestMarkFolderReadBatches(t *testing.T) {
	ctx := t.Context()
	type request struct {
		set                 string
		uid, envelope, body bool
	}
	calls := make(chan request, 256)
	a, user, _ := testIMAP(t, true, false, false, func(set imap.NumSet, opts *imap.FetchOptions) {
		_, uid := set.(imap.UIDSet)
		calls <- request{set.String(), uid, opts.Envelope, len(opts.BodySection) > 0}
	})
	var ids []string
	for _, count := range []int{100, 1} {
		for i := range count {
			seedMessage(t, user, "INBOX", fmt.Sprintf("letter-%d", len(ids)+i), imap.FlagFlagged)
		}
		rows, err := List(ctx, a, "inbox", count)
		if err != nil || len(rows) != count || len(calls) != 1 {
			t.Fatal("seeding message IDs", err)
		}
		<-calls
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
	}
	seen, err := MarkFolderRead(ctx, a, "inbox", ids)
	if err != nil || len(seen) != len(ids) || len(calls) != 4 {
		t.Fatalf("confirmed %d messages in %d FETCH requests: %v", len(seen), len(calls), err)
	}
	for _, set := range []string{"1:100", "101"} {
		if initial, verify := <-calls, <-calls; initial != (request{set, true, true, false}) || verify != (request{set, true, false, false}) {
			t.Fatalf("expected one identity check and flag confirmation per batch, got %+v and %+v", initial, verify)
		}
	}
	if m, err := Read(ctx, a, "inbox", ids[0]); err != nil || !m.Starred || m.Unread || m.Body != "Sample" {
		t.Fatalf("unexpected marked row %+v: %v", m, err)
	}
}

func TestMarkFolderReadRejectsStaleIdentities(t *testing.T) {
	ctx := t.Context()
	a, user, _ := testServer(t, true)
	seedMessage(t, user, "INBOX", "already", imap.FlagSeen)
	seedMessage(t, user, "INBOX", "target")
	seedMessage(t, user, "INBOX", "stale")
	seedMessage(t, user, "INBOX", "other")
	rows, err := List(ctx, a, "inbox", 10)
	if err != nil || len(rows) != 4 {
		t.Fatal("seeding message IDs", err)
	}
	stale := "imap-3-" + strings.Repeat("0", 32)
	seen, err := MarkFolderRead(ctx, a, "inbox", []string{rows[3].ID, rows[2].ID, stale})
	if err == nil || len(seen) != 2 || !seen[rows[3].ID] || !seen[rows[2].ID] {
		t.Fatalf("unexpected partial result %v: %v", seen, err)
	}
	rows, err = List(ctx, a, "inbox", 10)
	if err != nil || len(rows) != 4 || !rows[0].Unread || !rows[1].Unread || rows[2].Unread || rows[3].Unread {
		t.Fatalf("modified an unverified message: %+v, %v", rows, err)
	}
}

func TestMarkFolderReadChecksSourceAndStarredMembership(t *testing.T) {
	ctx := t.Context()
	a, user, _ := testServer(t, true)
	seedMessage(t, user, "INBOX", "same", imap.FlagFlagged)
	seedMessage(t, user, "垃圾邮件", "same")
	inbox := onlyMessage(t, a, "inbox").ID
	junk := onlyMessage(t, a, "junk").ID
	star := onlyMessage(t, a, "starred").ID
	if ids, err := MarkFolderRead(ctx, a, "junk", []string{inbox}); err == nil || len(ids) != 0 || !onlyMessage(t, a, "junk").Unread {
		t.Fatal("accepted an INBOX ID in another mailbox with the same UID and Message-ID")
	}
	if ids, err := MarkFolderRead(ctx, a, "junk", []string{junk}); err != nil || !ids[junk] || onlyMessage(t, a, "junk").Unread {
		t.Fatalf("failed to mark junk: %v", err)
	}
	if err := Action(ctx, a, "inbox", inbox, "unstar"); err != nil {
		t.Fatal(err)
	}
	if ids, err := MarkFolderRead(ctx, a, "starred", []string{star}); err == nil || len(ids) != 0 || !onlyMessage(t, a, "inbox").Unread {
		t.Fatal("marked a message no longer in the Starred search")
	}
}

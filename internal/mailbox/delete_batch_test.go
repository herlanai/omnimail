package mailbox

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestDeleteBatchMoveAndPurge(t *testing.T) {
	ctx := t.Context()
	a, user, _ := testServerWithMove(t, true, true)
	seedMessage(t, user, "Trash", "unrelated", imap.FlagDeleted)
	seedMessage(t, user, "Trash", "keep")
	var messages []Message
	for _, n := range []int{100, 1} {
		for i := range n {
			seedMessage(t, user, "INBOX", fmt.Sprintf("letter-%d", len(messages)+i), imap.FlagFlagged)
		}
		rows, err := List(ctx, a, "inbox", n)
		if err != nil || len(rows) != n {
			t.Fatal("seed inbox", err)
		}
		messages = append(messages, rows...)
	}
	seedMessage(t, user, "INBOX", "arrived-later")
	var ids []string
	for _, m := range messages {
		ids = append(ids, m.ID)
	}
	moved, err := DeleteBatch(ctx, a, "inbox", ids, "all")
	if err != nil || len(moved) != len(ids) {
		t.Fatalf("moved %d: %v", len(moved), err)
	}
	if onlyMessage(t, a, "inbox").Subject != "arrived-later" {
		t.Fatal("moved an unrelated arrival")
	}
	for _, i := range []int{0, 99, 100} {
		m := messages[i]
		next, err := Read(ctx, a, "trash", moved[m.ID])
		if err != nil || next.Subject != m.Subject || !next.Starred || !next.Unread {
			t.Fatalf("invalid Trash mapping for %s: %s, %v", m.Subject, next.Subject, err)
		}
	}
	deleted, err := DeleteBatch(ctx, a, "trash", slices.Collect(maps.Values(moved)), "all")
	if err != nil || len(deleted) != len(ids) {
		t.Fatalf("purged %d: %v", len(deleted), err)
	}
	for _, id := range moved {
		if next, ok := deleted[id]; !ok || next != "" {
			t.Fatal("unexpected purge mapping")
		}
	}
	status, err := user.Status("Trash", &imap.StatusOptions{NumMessages: true})
	if err != nil || status.NumMessages == nil || *status.NumMessages != 2 || onlyMessage(t, a, "trash").Subject != "keep" {
		t.Fatal("purged an unselected message or expunged a message marked Deleted by another client")
	}
}

func TestDeleteBatchChecksIdentityAndFlags(t *testing.T) {
	ctx := t.Context()
	a, user, _ := testServerWithMove(t, true, true)
	seedMessage(t, user, "INBOX", "same", imap.FlagFlagged)
	seedMessage(t, user, "Trash", "same")
	id := onlyMessage(t, a, "inbox").ID
	if got, err := DeleteBatch(ctx, a, "trash", []string{id}, "all"); !errors.Is(err, errStale) || len(got) != 0 {
		t.Fatal("accepted an inbox identity for permanent deletion")
	}
	star := onlyMessage(t, a, "starred").ID
	if err := Action(ctx, a, "inbox", id, "unstar"); err != nil {
		t.Fatal(err)
	}
	if got, err := DeleteBatch(ctx, a, "starred", []string{star}, "all"); !errors.Is(err, errStale) || len(got) != 0 {
		t.Fatal("moved mail no longer in the starred view")
	}
	seedMessage(t, user, "INBOX", "stale")
	fake := "imap-2-" + strings.Repeat("0", 32)
	got, err := DeleteBatch(ctx, a, "inbox", []string{fake, id, id}, "all")
	if !errors.Is(err, errStale) || len(got) != 1 || got[id] == "" || onlyMessage(t, a, "inbox").Subject != "stale" {
		t.Fatalf("unexpected partial result %+v, %v", got, err)
	}
}

func TestDeleteBatchRechecksReadScope(t *testing.T) {
	for key, folder := range map[string]string{"inbox": "INBOX", "trash": "Trash"} {
		for _, scope := range []string{"read", "unread"} {
			t.Run(key+"/"+scope, func(t *testing.T) {
				ctx := t.Context()
				a, user, _ := testServerWithMove(t, true, true)
				var flags []imap.Flag
				change := "read"
				if scope == "read" {
					flags = []imap.Flag{imap.FlagSeen}
					change = "unread"
				}
				seedMessage(t, user, folder, "first", flags...)
				seedMessage(t, user, folder, "second", flags...)
				rows, err := List(ctx, a, key, 10)
				if err != nil || len(rows) != 2 {
					t.Fatal("preview", err)
				}
				changed, matching := rows[0].ID, rows[1].ID
				if err := Action(ctx, a, key, changed, change); err != nil {
					t.Fatal(err)
				}
				got, err := DeleteBatch(ctx, a, key, []string{changed, matching}, scope)
				if _, ok := got[matching]; !errors.Is(err, errStale) || len(got) != 1 || !ok {
					t.Fatalf("unexpected partial result %+v, %v", got, err)
				}
				if left := onlyMessage(t, a, key); left.ID != changed || left.Unread != (change == "unread") {
					t.Fatal("did not preserve the message whose read state changed")
				}
			})
		}
	}
}

func TestDeleteBatchRejectsUnsafeFallbacks(t *testing.T) {
	if got, err := DeleteBatch(t.Context(), Account{}, "inbox", nil, "invalid"); !errors.Is(err, errAction) || len(got) != 0 {
		t.Fatalf("unexpected result for invalid scope: %v, %v", got, err)
	}
	a, user, _ := testServer(t, false)
	seedMessage(t, user, "INBOX", "original")
	seedMessage(t, user, "Trash", "kept")
	for key, want := range map[string]error{"inbox": errNoMove, "trash": errNoPurge} {
		id := onlyMessage(t, a, key).ID
		got, err := DeleteBatch(t.Context(), a, key, []string{id}, "all")
		if !errors.Is(err, want) || len(got) != 0 || onlyMessage(t, a, key).ID != id {
			t.Fatalf("unsafe %s operation: %v, %v", key, got, err)
		}
	}
}

func TestBatchCopyUIDs(t *testing.T) {
	const last = ^imap.UID(0)
	set := imap.UIDSet{{Start: 11, Stop: 12}, {Start: last, Stop: last}}
	if got := copyUIDs(set, 3); !slices.Equal(got, []imap.UID{11, 12, last}) {
		t.Fatalf("wrong UID mapping: %v", got)
	}
	for _, invalid := range []imap.NumSet{
		nil, imap.SeqSetNum(1), imap.UIDSetNum(0),
		imap.UIDSet{{Start: 1, Stop: last}},
		imap.UIDSet{{Start: 1, Stop: 2}, {Start: 2, Stop: 2}},
	} {
		if got := copyUIDs(invalid, 3); got != nil {
			t.Errorf("accepted invalid COPYUID %v", invalid)
		}
	}
}

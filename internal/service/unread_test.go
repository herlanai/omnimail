package service

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestStateUnreadByFolder(t *testing.T) {
	const other = "reader@demo.invalid"
	s := popService(t)
	addIMAPFixture(t, s, other, "imap.demo.invalid")
	pop := []mailbox.Message{
		{ID: "shared", Folder: "inbox", Subject: "Weekly digest", Unread: true, Starred: true},
		{ID: "offer", Folder: "inbox", Subject: "Flash sale", Unread: true},
		{ID: "letter", Folder: "inbox", Unread: true},
		{ID: "read", Folder: "inbox", Starred: true},
		{ID: "junk", Folder: "junk", Unread: true, Starred: true},
		{ID: "trash", Folder: "trash", Unread: true, Starred: true},
		{ID: "sent", Folder: "sent", Unread: true},
		{ID: "draft-1", Folder: "drafts", Unread: true},
		{ID: "draft-2", Folder: "drafts"},
	}
	// Include rows beyond the 50-message first page, with no cached bodies.
	for i := range 50 {
		m := popLetter(i)
		pop = append(pop, mailbox.Message{ID: m.ID, Folder: "inbox", Subject: "Newsletter", Unread: true})
	}
	if err := s.changeMail(popAddress, pop, nil, nil); err != nil {
		t.Fatal(err)
	}
	imap := []mailbox.Message{
		{ID: "shared", Folder: "inbox", Subject: "Weekly digest", Unread: true, Starred: true},
		{ID: "flagged", Folder: "starred", Unread: true, Starred: true},
		{ID: "unflagged", Folder: "starred", Unread: true},
		{ID: "read", Folder: "starred", Starred: true},
	}
	if err := s.changeMail(other, imap, nil, nil); err != nil {
		t.Fatal(err)
	}
	accounts, revision := slices.Clone(s.read().Accounts), s.accountSet
	check := func(inbox int, want FolderUnread) {
		t.Helper()
		got := s.State(t.Context(), struct{}{}).Accounts
		if len(got) != 2 || got[0].Email != popAddress || got[1].Email != other {
			t.Fatal("unexpected account list")
		}
		if a := got[0]; a.Unread != inbox || a.Drafts != 2 || a.UnreadByFolder != want {
			t.Fatalf("POP: inbox=%d drafts=%d folders=%+v, want %d, 2, %+v", a.Unread, a.Drafts, a.UnreadByFolder, inbox, want)
		}
		if a := got[1]; a.Unread != 0 || a.Drafts != 0 || a.UnreadByFolder != (FolderUnread{Subscriptions: 1, Starred: 1}) {
			t.Fatalf("IMAP counts crossed accounts or counted stars twice: %+v", a)
		}
		if !reflect.DeepEqual(accounts, s.read().Accounts) || revision != s.accountSet {
			t.Fatal("view counts changed the stored account configuration")
		}
	}
	want := FolderUnread{Subscriptions: 51, Promotions: 1, Starred: 1, Junk: 1, Trash: 1, Sent: 1}
	check(1, want)
	action(t, s, popAddress, "subscriptions", "shared", "read")
	want.Subscriptions, want.Starred = 50, 0
	check(1, want)
	action(t, s, popAddress, "subscriptions", "shared", "unread")
	action(t, s, popAddress, "subscriptions", "shared", "inbox")
	want.Starred = 1
	check(2, want)
	action(t, s, popAddress, "inbox", "shared", "promotions")
	want.Promotions++
	s = openDemo(t, s.dir)
	check(1, want)
	custom := createMailFolder(t, s, popAddress, "Customers")
	move := MoveInput{Email: popAddress, Folder: "promotions", ID: "shared", Destination: custom, Kind: "single"}
	if got := s.Move(t.Context(), move); got.Error != "" {
		t.Fatal(got.Error)
	}
	want.Promotions--
	check(1, want) // The same local star is still unread in the starred view.
	if got := s.State(t.Context(), struct{}{}).Accounts[0].Folders; len(got) != 1 || got[0].Unread != 1 {
		t.Fatalf("custom folder unread count: %+v", got)
	}
	if got := s.ReadFolder(t.Context(), ReadFolderInput{popAddress, custom}); got.Error != "" || got.Count != 1 {
		t.Fatalf("mark custom folder read: %+v", got)
	}
	want.Starred = 0
	check(1, want)
}

func TestUnreadByFolderJSON(t *testing.T) {
	for _, test := range []struct {
		counts FolderUnread
		want   string
	}{
		{FolderUnread{}, ""},
		{FolderUnread{Subscriptions: 3}, `{"subscriptions":3}`},
	} {
		raw, err := json.Marshal(Account{UnreadByFolder: test.counts})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["unreadByFolder"]) != test.want || string(fields["unread"]) != "0" || string(fields["drafts"]) != "0" {
			t.Fatalf("unexpected account counts: %s", raw)
		}
	}
}

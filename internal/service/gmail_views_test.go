package service

import (
	"context"
	"slices"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestGmailViewsPOPCacheAndLocalFiling(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	const email = "reader@gmail.com"
	server := mailbox.Account{Email: email, Protocol: "pop3", Host: "pop.gmail.com", Port: 995, Username: "recent:" + email}
	if got := s.storeAccount(server, "Gmail", accountSecret{Password: "fixture"}); got.Error != "" {
		t.Fatal(got.Error)
	}
	folder := createMailFolder(t, s, email, "Projects")
	if got := s.Folder(ctx, FolderInput{Email: email, Folder: folder, Action: "reorder", After: "social"}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if got := s.Folder(ctx, FolderInput{Email: email, Folder: folder, Action: "saveRule", Kind: "subject", Value: "Project status"}); got.Error != "" {
		t.Fatal(got.Error)
	}
	rows := []mailbox.Message{
		{ID: "order", Subject: "Order confirmation", GmailCategory: "promotions"},
		{ID: "social", Subject: "Flash sale", GmailCategory: "social"},
		{ID: "notice", Subject: "Newsletter", GmailCategory: "updates"},
		{ID: "primary", Subject: "Coupon", GmailCategory: "inbox"},
		{ID: "fallback", Subject: "Weekly digest"},
		{ID: "filed", Subject: "Project status", GmailCategory: "updates"},
	}
	for i := range rows {
		rows[i].Folder, rows[i].Body = "inbox", "Body of "+rows[i].ID
		rows[i].Unread, rows[i].Full = true, true
	}
	if err := s.changeMail(email, rows, nil, nil); err != nil {
		t.Fatal(err)
	}
	s = openDemo(t, s.dir)
	account := s.State(ctx, struct{}{}).Accounts[0]
	want := FolderUnread{Social: 1, Updates: 1, Promotions: 1, Subscriptions: 1}
	if !account.GmailCategories || account.Unread != 1 || account.UnreadByFolder != want ||
		len(account.Folders) != 1 || account.Folders[0].Unread != 1 || account.Folders[0].After != "social" {
		t.Fatalf("wrong category counts or placement: %+v", account)
	}
	for view, id := range map[string]string{
		"promotions": "order", "social": "social", "updates": "notice", "inbox": "primary",
		"subscriptions": "fallback", folder: "filed",
	} {
		q := MailQuery{Email: email, Folder: view, Cached: true}
		got := s.List(ctx, q)
		if got.Error != "" || len(got.Messages) != 1 || got.Messages[0].ID != id || got.Messages[0].Folder != view {
			t.Fatalf("wrong cached list for %s: %+v", view, got)
		}
		q.ID, q.Peek = id, true
		got = s.Read(ctx, q)
		if got.Error != "" || len(got.Messages) != 1 || got.Messages[0].Body != "Body of "+id || got.Messages[0].Folder != view {
			t.Fatalf("wrong cached message for %s: %+v", view, got)
		}
	}
	// The local destination takes priority without changing Gmail metadata.
	source := "promotions"
	for _, dest := range []string{"social", "updates", "inbox", "promotions"} {
		got := s.Move(ctx, MoveInput{Email: email, Folder: source, ID: "order", Destination: dest, Kind: "single"})
		if got.Error != "" || got.Count != 1 || s.read().localIndex(email, dest, "order") < 0 {
			t.Fatalf("move %s -> %s: %+v", source, dest, got)
		}
		source = dest
	}
	action(t, s, email, "social", "social", "inbox")
	s = openDemo(t, s.dir)
	msg, err := s.cachedMessage(s.read(), email, "social")
	if err != nil || msg.GmailCategory != "social" || msg.Folder != "inbox" || !s.read().inView(email, "inbox", msg) {
		t.Fatalf("lost native metadata or local override after reopen: %+v %v", msg, err)
	}
}

func TestGmailViewsIMAPBatchScope(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	const email = "workspace@demo.invalid"
	addIMAPFixture(t, s, email, "imap.gmail.com")
	var rows []mailbox.Message
	for _, view := range []string{"social", "updates", "promotions", "inbox"} {
		m := imapFixture(email, "id-"+view)
		m.GmailCategory = view
		rows = append(rows, m)
	}
	if err := s.changeMail(email, rows, nil, nil); err != nil {
		t.Fatal(err)
	}
	if !s.State(ctx, struct{}{}).Accounts[0].GmailCategories {
		t.Fatal("Gmail-hosted IMAP account missing categories")
	}
	stale := s.actionWith(ctx, ActionInput{email, "inbox", "id-social", "read"},
		func(context.Context, mailbox.Account, string, string, string) error {
			t.Fatal("stale category caused an IMAP request")
			return nil
		})
	if stale.Error != staleMessage {
		t.Fatal("incorrect stale view handling")
	}
	read := s.readFolderWith(ctx, ReadFolderInput{email, "social"},
		func(_ context.Context, _ mailbox.Account, source string, ids []string) (map[string]bool, error) {
			if source != "inbox" || !slices.Equal(ids, []string{"id-social"}) {
				t.Fatalf("wrong mark-read scope %s %v", source, ids)
			}
			return map[string]bool{"id-social": true}, nil
		})
	if read.Error != "" || read.Count != 1 {
		t.Fatalf("mark-read: %+v", read)
	}
	confirm := previewDeletion(t, s, DeleteBatchInput{Email: email, Folder: "updates", Scope: "all"}, 1)
	result := s.deleteBatchWith(ctx, confirm,
		func(_ context.Context, _ mailbox.Account, source string, ids []string, scope string) (map[string]string, error) {
			if source != "inbox" || !slices.Equal(ids, []string{"id-updates"}) || scope != "all" {
				t.Fatalf("wrong delete scope %s %v %s", source, ids, scope)
			}
			return map[string]string{"id-updates": "trashed"}, nil
		})
	if result.Error != "" || result.Count != 1 {
		t.Fatalf("delete: %+v", result)
	}
	a := s.State(ctx, struct{}{}).Accounts[0]
	if a.Unread != 1 || a.UnreadByFolder != (FolderUnread{Promotions: 1, Trash: 1}) {
		t.Fatalf("batch affected unrelated categories: %+v", a.UnreadByFolder)
	}
}

func TestGmailViewsRequireSupportedAccount(t *testing.T) {
	s, ctx := popService(t), t.Context()
	if s.State(ctx, struct{}{}).Accounts[0].GmailCategories {
		t.Fatal("Gmail tabs on another provider")
	}
	createMailFolder(t, s, popAddress, "Social")
	for _, view := range []string{"social", "updates"} {
		if s.List(ctx, MailQuery{Email: popAddress, Folder: view, Cached: true}).Error != invalidAction ||
			s.ReadFolder(ctx, ReadFolderInput{popAddress, view}).Error != invalidAction ||
			s.DeleteBatch(ctx, DeleteBatchInput{Email: popAddress, Folder: view, Scope: "all", Preview: true}).Error != invalidAction {
			t.Fatalf("unexpected Gmail tab %s for another provider", view)
		}
	}
	for _, a := range []Account{{Email: personal, Local: true}, {Email: personal, Google: true}} {
		d := store{Accounts: []Account{a}, Servers: map[string]mailbox.Account{personal: {Host: "imap.gmail.com", Port: 993}}}
		if d.gmailCategories(personal) || d.inboxCategory(personal, mailbox.Message{GmailCategory: "social", Subject: "Flash sale"}) != "promotions" {
			t.Fatal("unavailable account received native categories")
		}
	}
}

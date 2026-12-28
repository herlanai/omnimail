package service

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func action(t *testing.T, s *Service, email, folder, id, name string) {
	t.Helper()
	if status := s.Action(t.Context(), ActionInput{Email: email, Folder: folder, ID: id, Action: name}); status.Error != "" {
		t.Fatalf("%s on %s/%s/%s: %s", name, email, folder, id, status.Error)
	}
}

func listed(t *testing.T, s *Service, email, folder, id string, want bool) mailbox.Message {
	t.Helper()
	result := s.List(t.Context(), MailQuery{Email: email, Folder: folder})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	count := 0
	var found mailbox.Message
	for _, m := range result.Messages {
		if m.ID == id {
			found = m
			count++
		}
		if m.Body != "" || m.HTML != "" || m.Markdown != "" || len(m.Attachments) > 0 {
			t.Fatal("a row exposed full content")
		}
	}
	if count > 1 || (count == 1) != want {
		t.Fatalf("%s/%s has %d copies of %s, expected present=%t", email, folder, count, id, want)
	}
	return found
}

func TestInboxCategories(t *testing.T) {
	var d store
	for _, tc := range []struct{ from, subject, category string }{
		{"person@example.org", "产品评审", "inbox"},
		{"newsletter@example.org", "Weekly issue", "subscriptions"},
		{"editor@notes.substack.com", "Updates", "subscriptions"},
		{"editor@not-substack.com", "Updates", "inbox"},
		{"user@example.org", "Daily digest", "subscriptions"},
		{"newsletter@example.org", "Flash sale: 20% off", "promotions"},
		{"user@example.org", "会员专属优惠", "promotions"},
		{"user@example.org", "Re: special offer", "inbox"},
		{"user@example.org", "回复：优惠券", "inbox"},
	} {
		m := mailbox.Message{ID: "test", Folder: "inbox", From: tc.from, Subject: tc.subject}
		if got := d.inboxCategory(personal, m); got != tc.category {
			t.Errorf("%q is %q, want %q", tc.subject, got, tc.category)
		}
		if !d.inView(personal, tc.category, m) || physicalFolder(tc.category) != "inbox" {
			t.Error("wrong physical inbox mapping")
		}
	}
}

func TestSingleMessageCategoryIsolation(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	m := mailbox.Message{ID: "target", Folder: "inbox", From: "newsletter@example.org", Subject: "限时折扣", Body: "first", Unread: true}
	m.Full = true
	other := m
	other.ID = "other"
	if err := s.changeMail(personal, []mailbox.Message{m, other}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.changeMail(work, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	action(t, s, personal, "promotions", "target", "subscriptions")
	s = openDemo(t, s.dir)
	listed(t, s, personal, "promotions", "target", false)
	listed(t, s, personal, "promotions", "other", true)
	listed(t, s, work, "promotions", "target", true)
	if m := listed(t, s, personal, "subscriptions", "target", true); !m.Unread || m.Folder != "subscriptions" {
		t.Fatal("classification changed unread state or lost category")
	}
	if stale := s.Read(ctx, MailQuery{Email: personal, Folder: "promotions", ID: "target"}); stale.Error == "" {
		t.Fatal("stale category read succeeded")
	}
	if got := s.Read(ctx, MailQuery{Email: personal, Folder: "subscriptions", ID: "target"}); got.Error != "" || len(got.Messages) != 1 || got.Messages[0].Unread || got.Messages[0].Body != "first" {
		t.Fatalf("read after classification: %+v", got)
	}
	action(t, s, personal, "subscriptions", "target", "inbox")
	listed(t, s, personal, "inbox", "target", true)
	action(t, s, personal, "inbox", "target", "promotions")
	listed(t, s, personal, "promotions", "target", true)
	action(t, s, personal, "promotions", "target", "trash")
	action(t, s, personal, "trash", "target", "inbox")
	s = openDemo(t, s.dir)
	listed(t, s, personal, "inbox", "target", true)
	listed(t, s, personal, "promotions", "target", false)
	listed(t, s, work, "promotions", "target", true)
}

func TestFlagsAndMoves(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	item := "in-1"
	before := s.State(ctx, struct{}{}).Accounts[0].Unread
	action(t, s, personal, "inbox", item, "read")
	if listed(t, s, personal, "inbox", item, true).Unread || s.State(ctx, struct{}{}).Accounts[0].Unread != before-1 {
		t.Fatal("read count did not change")
	}
	action(t, s, personal, "inbox", item, "unread")
	action(t, s, personal, "inbox", item, "star")
	if !listed(t, s, personal, "starred", item, true).Unread {
		t.Fatal("star changed read state")
	}
	action(t, s, personal, "starred", item, "unstar")
	listed(t, s, personal, "starred", item, false)
	action(t, s, personal, "inbox", item, "star")
	action(t, s, personal, "starred", item, "junk")
	listed(t, s, personal, "inbox", item, false)
	listed(t, s, personal, "starred", item, false)
	listed(t, s, personal, "junk", item, true)
	action(t, s, personal, "junk", item, "inbox")
	if !listed(t, s, personal, "starred", item, true).Starred {
		t.Fatal("lost star on restore")
	}
	action(t, s, personal, "inbox", item, "trash")
	s = openDemo(t, s.dir)
	listed(t, s, personal, "trash", item, true)
	action(t, s, personal, "trash", item, "inbox")
	if !listed(t, s, personal, "inbox", item, true).Unread || s.State(ctx, struct{}{}).Accounts[0].Unread != before {
		t.Fatal("restored unread count mismatch")
	}
}

func TestActionRejectsWrongTarget(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	before := s.read()
	for _, request := range []ActionInput{
		{work, "inbox", "in-1", "junk"},
		{personal, "trash", "in-1", "inbox"},
		{personal, "subscriptions", "in-1", "read"},
		{personal, "starred", "in-1", "trash"},
		{personal, "drafts", "in-1", "trash"},
		{personal, "sent", "sent-1", "promotions"},
		{personal, "inbox", "in-1", "delete"},
		{personal, "inbox", "in-1", "check"},
		{personal, "inbox", "", "star"},
		{personal, "inbox", strings.Repeat("a", 257), "read"},
		{"unknown@example.org", "inbox", "in-1", "read"},
	} {
		if status := s.Action(ctx, request); status.Error == "" {
			t.Errorf("unexpected action success: %+v", request)
		}
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if status := s.Action(canceled, ActionInput{personal, "inbox", "in-1", "trash"}); status.Error == "" {
		t.Fatal("canceled action changed mailbox")
	}
	if !reflect.DeepEqual(before, s.read()) {
		t.Fatal("invalid actions changed workspace")
	}
}

func TestDraftToTrashDetachesChat(t *testing.T) {
	s := openDemo(t, t.TempDir())
	tx := s.State(t.Context(), struct{}{}).Chats[0]
	c := s.OpenChat(t.Context(), ChatID{ID: tx.ID}).Chat
	if c == nil || !c.Saved || c.MessageID == "" {
		t.Fatal("expected demo chat")
	}
	action(t, s, c.Email, "drafts", c.MessageID, "trash")
	if old := s.OpenChat(t.Context(), ChatID{ID: tx.ID}).Chat; old == nil || old.Saved || old.MessageID != "" {
		t.Fatal("removed draft remained editable by chat")
	}
	listed(t, s, c.Email, "trash", c.MessageID, true)
}

func TestConcurrentActionsAreSerialized(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	start := make(chan struct{})
	var group sync.WaitGroup
	for _, dest := range []string{"trash", "junk"} {
		group.Go(func() {
			<-start
			s.Action(ctx, ActionInput{personal, "inbox", "in-1", dest})
		})
	}
	group.Go(func() {
		<-start
		s.Read(ctx, MailQuery{Email: personal, Folder: "inbox", ID: "in-1"})
		s.State(ctx, struct{}{})
		s.List(ctx, MailQuery{Email: personal, Folder: "inbox"})
	})
	close(start)
	group.Wait()
	s = openDemo(t, s.dir)
	var matches int
	for _, m := range s.read().Messages[personal] {
		if m.ID == "in-1" && (m.Folder == "junk" || m.Folder == "trash") {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("wrong target count after concurrent actions: %d", matches)
	}
}

func TestPinnedOrderAndPeek(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	query := MailQuery{Email: personal, Folder: "inbox", ID: "in-3", Peek: true}
	action(t, s, personal, "inbox", query.ID, "pin")
	s = openDemo(t, s.dir)
	rows := s.List(ctx, query).Messages
	if len(rows) < 4 || !rows[0].Pinned || rows[0].ID != query.ID || rows[1].ID != "in-0" {
		t.Fatal("pin order did not persist")
	}
	page := query
	page.Offset = 1
	if got := s.List(ctx, page).Messages; !reflect.DeepEqual(got, rows[1:]) {
		t.Fatal("offset was applied before pin order")
	}
	if peek := s.Read(ctx, query); peek.Error != "" || len(peek.Messages) != 1 || !peek.Messages[0].Unread || peek.Messages[0].Body == "" {
		t.Fatal("peek should fetch the full body without marking read", peek.Error)
	}
	if !listed(t, s, personal, "inbox", query.ID, true).Unread {
		t.Fatal("peek changed unread status")
	}
	if r := s.Action(ctx, ActionInput{work, "inbox", query.ID, "pin"}); r.Error == "" {
		t.Fatal("pinned another account's mail")
	}
	action(t, s, personal, "inbox", query.ID, "unpin")
	if first := s.List(ctx, query).Messages[0]; first.Pinned || first.ID != "in-0" {
		t.Fatal("unpin failed")
	}
}

package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func previewDeletion(t *testing.T, s *Service, r DeleteBatchInput, expected int) DeleteBatchInput {
	t.Helper()
	r.Preview = true
	res := s.DeleteBatch(t.Context(), r)
	if res.Error != "" || res.Count != expected || res.Token == "" || len(res.Examples) != min(3, expected) {
		t.Fatalf("wrong preview for %+v: %+v", r, res)
	}
	for _, example := range res.Examples {
		if len([]rune(example)) > 121 {
			t.Fatal("unbounded subject in preview")
		}
	}
	r.Preview, r.Token = false, res.Token
	return r
}

func TestDeleteBatchLocalAllPages(t *testing.T) {
	s, ctx := popService(t), t.Context()
	custom := createMailFolder(t, s, popAddress, "Customers")
	rows := []mailbox.Message{
		{ID: "digest", Folder: "inbox", Subject: "Newsletter", Unread: true},
		{ID: "filed", Folder: "inbox", Unread: true},
		{ID: "read", Folder: "inbox"},
		{ID: "sent", Folder: "sent", Unread: true},
	}
	for i := range 56 {
		m := imapFixture(popAddress, fmt.Sprintf("pop-%d", i))
		m.Starred = i == 0
		m.Subject = strings.Repeat("新邮件", 60)
		rows = append(rows, m)
	}
	if err := s.changeMail(popAddress, rows, nil, func(d *store) {
		d.classify(popAddress, "filed", custom)
		d.classify(popAddress, "pop-0", "inbox")
		d.Pins = map[string]map[string]bool{popAddress: {"pop-0": true, "filed": true}}
	}); err != nil {
		t.Fatal(err)
	}
	q := previewDeletion(t, s, DeleteBatchInput{Email: popAddress, Folder: "inbox", Scope: "unread"}, 56)
	if got := s.DeleteBatch(ctx, q); got.Error != "" || got.Count != 56 {
		t.Fatalf("move: %+v", got)
	}
	s = openDemo(t, s.dir)
	d := s.read()
	if d.Categories[popAddress]["pop-0"] != "" || d.Pins[popAddress]["pop-0"] || !d.Pins[popAddress]["filed"] {
		t.Fatal("wrong filing or pin cleanup")
	}
	for _, m := range rows[4:] {
		cached, err := s.cachedMessage(d, popAddress, m.ID)
		if err != nil || cached.Folder != "trash" || !cached.Unread || cached.Starred != m.Starred || cached.Body != m.Body || cached.RichBody != m.RichBody || !slices.Equal(cached.Attachments, m.Attachments) {
			t.Fatalf("local trash lost content or metadata for %s: %v", m.ID, err)
		}
	}
	a := s.State(ctx, struct{}{}).Accounts[0]
	if a.Unread != 0 || a.UnreadByFolder != (FolderUnread{Trash: 56, Subscriptions: 1, Sent: 1}) || a.Folders[0].Unread != 1 {
		t.Fatalf("incorrect badges: %+v", a)
	}
	previewDeletion(t, s, DeleteBatchInput{Email: popAddress, Folder: "inbox", Scope: "read"}, 1)
	if got := s.DeleteBatch(ctx, q); got.Error != "匹配结果已变化，请重新预览" || got.Count != 0 {
		t.Fatalf("accepted reused confirmation: %+v", got)
	}
}

func TestDeleteBatchPreviewAndScope(t *testing.T) {
	s, ctx := popService(t), t.Context()
	custom := createMailFolder(t, s, popAddress, "Customers")
	for _, q := range []DeleteBatchInput{
		{Email: popAddress, Folder: custom, Scope: "all"},
		{Email: popAddress, Folder: "inbox", Scope: "all", Permanent: true},
		{Email: popAddress, Folder: "trash", Scope: "all"},
		{Email: popAddress, Folder: "inbox"},
		{Email: popAddress, Folder: "drafts", Scope: "read"},
		{Email: popAddress, Folder: "drafts", Scope: "unread"},
		{Email: "missing", Folder: "sent", Scope: "all"},
	} {
		q.Preview = true
		if got := s.DeleteBatch(ctx, q); got.Error == "" || got.Count != 0 || got.Token != "" {
			t.Fatalf("invalid selection accepted: %+v", q)
		}
	}
	q := DeleteBatchInput{Email: popAddress, Folder: "inbox", Scope: "all"}
	previewDeletion(t, s, q, 0)
	if err := s.changeMail(popAddress, []mailbox.Message{popLetter(1)}, nil, nil); err != nil {
		t.Fatal(err)
	}
	confirm := previewDeletion(t, s, q, 1)
	stale := func(r DeleteBatchInput) {
		t.Helper()
		if got := s.DeleteBatch(ctx, r); got.Error != "匹配结果已变化，请重新预览" || got.Count != 0 {
			t.Fatalf("accepted stale confirmation: %+v", got)
		}
	}
	stale(q)
	other := confirm
	other.Scope = "unread"
	stale(other)
	if err := s.changeMail(popAddress, []mailbox.Message{popLetter(2)}, nil, nil); err != nil {
		t.Fatal(err)
	}
	stale(confirm)
	confirm = previewDeletion(t, s, q, 2)
	if err := s.changeMail(popAddress, []mailbox.Message{popLetter(3)}, []string{"pop-1"}, nil); err != nil {
		t.Fatal(err)
	}
	stale(confirm) // unchanged count, replaced identity
	confirm = previewDeletion(t, s, q, 2)
	if res := s.storeAccount(s.read().Servers[popAddress], "POP", accountSecret{Password: "rotated"}); res.Error != "" {
		t.Fatal(res.Error)
	}
	stale(confirm)
	previewDeletion(t, s, q, 2)
}

func TestDeleteBatchDrafts(t *testing.T) {
	s := letterDemo(t)
	m := imapFixture(personal, "local-draft")
	m.Folder = "drafts"
	if err := s.changeMail(personal, []mailbox.Message{m}, nil, func(d *store) {
		d.Chats = []Chat{
			{Email: personal, MessageID: m.ID, Saved: true},
			{Email: work, MessageID: m.ID, Saved: true},
		}
	}); err != nil {
		t.Fatal(err)
	}
	request := DeleteBatchInput{Email: personal, Folder: "drafts", Scope: "all"}
	count := s.State(t.Context(), struct{}{}).Accounts[0].Drafts
	q := previewDeletion(t, s, request, count)
	m.Body = "edited"
	if err := s.changeMail(personal, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := s.DeleteBatch(t.Context(), q); got.Error != "匹配结果已变化，请重新预览" {
		t.Fatalf("edited draft should require new preview: %+v", got)
	}
	q = previewDeletion(t, s, request, count)
	if got := s.DeleteBatch(t.Context(), q); got.Error != "" || got.Count != count {
		t.Fatalf("draft move: %+v", got)
	}
	d := openDemo(t, s.dir).read()
	if d.localIndex(personal, "trash", m.ID) < 0 || d.Chats[0].Saved || d.Chats[0].MessageID != "" || !d.Chats[1].Saved || d.Chats[1].MessageID != m.ID {
		t.Fatal("failed to detach only affected chat")
	}
}

func TestDeleteBatchPOPPurge(t *testing.T) {
	s, ctx := popService(t), t.Context()
	m := popLetter(1)
	m.Folder = "trash"
	if err := s.changeMail(popAddress, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	d := s.read()
	fetch := func(_ context.Context, _ mailbox.Account, _ map[string]bool) ([]mailbox.Message, error) {
		q := previewDeletion(t, s, DeleteBatchInput{Email: popAddress, Folder: "trash", Scope: "all", Permanent: true}, 1)
		if got := s.DeleteBatch(ctx, q); got.Error != "" || got.Count != 1 {
			t.Fatalf("purge: %+v", got)
		}
		return []mailbox.Message{popLetter(1)}, nil
	}
	if err := s.downloadPOP(ctx, d, popAddress, fetch, newSync(d, popAddress)); err != nil {
		t.Fatal(err)
	}
	s = openDemo(t, s.dir)
	d = s.read()
	if len(d.Messages[popAddress]) != 0 {
		t.Fatal("in-flight fetch resurrected purged mail")
	}
	fetch = func(_ context.Context, _ mailbox.Account, known map[string]bool) ([]mailbox.Message, error) {
		if !known[m.ID] {
			t.Fatal("purged UIDL forgotten after restart")
		}
		return []mailbox.Message{popLetter(1), popLetter(2)}, nil
	}
	if err := s.downloadPOP(ctx, d, popAddress, fetch, newSync(d, popAddress)); err != nil {
		t.Fatal(err)
	}
	if rows := s.read().Messages[popAddress]; len(rows) != 1 || rows[0].ID != "pop-2" {
		t.Fatal("purge must not affect incoming mail")
	}
}

func TestDeleteBatchWaitsForPendingRead(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	m := imapFixture(email, "pending")
	m.Folder = "trash"
	if err := s.changeMail(email, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	q := previewDeletion(t, s, DeleteBatchInput{Email: email, Folder: "trash", Scope: "unread", Permanent: true}, 1)
	synctest.Test(t, func(t *testing.T) {
		release := s.queueReadFlag(t.Context(), s.read().secretID(email), m.ID)
		go func() {
			purge := func(context.Context, mailbox.Account, string, []string, string) (map[string]string, error) {
				t.Error("sent unconfirmed purge to server")
				return nil, nil
			}
			if got := s.deleteBatchWith(t.Context(), q, purge); got.Error != staleSelection || got.Count != 0 {
				t.Errorf("wrong result after pending read: %+v", got)
			}
		}()
		synctest.Wait()
		m.Unread = false
		if err := s.changeMail(email, []mailbox.Message{m}, nil, nil); err != nil {
			t.Error(err)
		}
		release()
	})
}

func TestDeleteBatchIMAPPartialResult(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	var rows []mailbox.Message
	for _, id := range []string{"one", "two", "three", "outside"} {
		rows = append(rows, imapFixture(email, id))
	}
	if err := s.changeMail(email, rows, nil, func(d *store) {
		for _, m := range rows[:3] {
			d.classify(email, m.ID, "subscriptions")
		}
	}); err != nil {
		t.Fatal(err)
	}
	q := previewDeletion(t, s, DeleteBatchInput{Email: email, Folder: "subscriptions", Scope: "unread"}, 3)
	move := func(_ context.Context, server mailbox.Account, source string, ids []string, scope string) (map[string]string, error) {
		slices.Sort(ids)
		if source != "inbox" || scope != "unread" || server.Email != email || !slices.Equal(ids, []string{"one", "three", "two"}) {
			t.Fatal("wrong physical source or selection")
		}
		return map[string]string{"one": "trash-1", "two": "", "outside": ""}, errors.New("interrupted")
	}
	if got := s.deleteBatchWith(t.Context(), q, move); got.Error != "interrupted" || got.Count != 2 {
		t.Fatalf("partial move: %+v", got)
	}
	s = openDemo(t, s.dir)
	d := s.read()
	if len(d.Messages[email]) != 3 || d.localIndex(email, "subscriptions", "three") < 0 || d.localIndex(email, "inbox", "outside") < 0 || len(d.Categories[email]) != 1 {
		t.Fatal("unconfirmed or unrelated mail changed")
	}
	dest, err := s.cachedMessage(d, email, "trash-1")
	if err != nil || dest.Folder != "trash" || dest.Body != rows[0].Body || !slices.Equal(dest.Attachments, rows[0].Attachments) {
		t.Fatalf("IMAP move lost cached body or attachments: %v", err)
	}
	q = previewDeletion(t, s, DeleteBatchInput{Email: email, Folder: "trash", Scope: "all", Permanent: true}, 1)
	purge := func(_ context.Context, _ mailbox.Account, source string, ids []string, scope string) (map[string]string, error) {
		if source != "trash" || scope != "all" || !slices.Equal(ids, []string{"trash-1"}) {
			t.Fatal("wrong purge source or selection")
		}
		return map[string]string{"trash-1": ""}, nil
	}
	if got := s.deleteBatchWith(t.Context(), q, purge); got.Error != "" || got.Count != 1 {
		t.Fatalf("IMAP purge: %+v", got)
	}
	if d := openDemo(t, s.dir).read(); len(d.Messages[email]) != 2 {
		t.Fatal("purge was not persisted")
	}
}

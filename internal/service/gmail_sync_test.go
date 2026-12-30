package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestGmailPOPRefreshAndBackfill(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	server := mailbox.Account{Email: popAddress, Host: "pop.gmail.com", Port: 995, Protocol: "pop3", Username: "recent:" + popAddress}
	if status := s.storeAccount(server, "Gmail", accountSecret{Password: "incoming"}); status.Error != "" {
		t.Fatal(status.Error)
	}
	old, newMail := popLetter(1), popLetter(2)
	old.Subject, old.Full, old.Starred = "Spaceship 订单摘要", true, true
	newMail.HeaderID = "source"
	if err := s.changeMail(popAddress, []mailbox.Message{old}, nil, nil); err != nil {
		t.Fatal(err)
	}
	saved := &mailbox.AISummary{Text: "Order", Count: 2, Links: []mailbox.SummaryLink{{
		Phrase: "Order", Quote: newMail.Body,
		Source: &mailbox.SummaryTarget{ID: newMail.ID, HeaderID: newMail.HeaderID, Folder: "inbox", Date: newMail.Date, From: newMail.From},
	}}}
	if r := s.SaveSummary(ctx, SaveSummaryInput{Email: popAddress, Folder: "inbox", ID: old.ID, Date: old.Date, Summary: saved}); r.Error != "" {
		t.Fatal(r.Error)
	}
	var updates []MailUpdate
	s.OnMail = func(event MailUpdate) { updates = append(updates, event) }
	fetch := func(_ context.Context, _ mailbox.Account, known map[string]bool) ([]mailbox.Message, error) {
		if !known[old.ID] {
			t.Fatal("retrieved an old POP delivery again")
		}
		if !known[newMail.ID] {
			return []mailbox.Message{newMail}, nil
		}
		return nil, nil
	}
	calls := 0
	s.gmailLookup = func(_ context.Context, a mailbox.Account, rows []mailbox.Message, _ uint32) (map[string]mailbox.GmailMatch, error) {
		calls++
		if len(rows) != 2 || a.Password != "incoming" || a.Protocol != "pop3" {
			t.Fatal("missing Gmail metadata or credentials")
		}
		for _, row := range rows {
			if row.Body != "" || row.Attachments != nil || row.AISummary != nil {
				t.Fatal("unnecessary message content in category lookup")
			}
		}
		if calls == 2 {
			return nil, errors.New("IMAP unavailable")
		}
		category := "promotions"
		if calls > 2 {
			category = "updates"
		}
		return map[string]mailbox.GmailMatch{
			old.ID:     {Category: category, UID: 123, Validity: 7},
			newMail.ID: {Category: "social", UID: 130, Validity: 7},
		}, nil
	}
	q := MailQuery{Email: popAddress, Folder: "promotions"}
	for i, folder := range []string{"promotions", "promotions", "updates", "updates"} {
		q.Folder = folder
		got := s.list(ctx, q, fetch)
		if got.Error != "" || len(got.Messages) != 1 || got.Messages[0].ID != old.ID || (got.Warning == gmailWarning) != (i == 1) {
			t.Fatalf("refresh %d: %+v", i, got)
		}
	}
	if calls != 4 || len(updates) != 2 || updates[1].NewCount != 0 {
		t.Fatalf("category-only updates must refresh views without new mail alerts: %d %+v", calls, updates)
	}
	s = openDemo(t, s.dir)
	q.ID, q.Cached, q.Peek = old.ID, true, true
	got := s.Read(ctx, q)
	if got.Error != "" || len(got.Messages) != 1 {
		t.Fatalf("offline after restart: %+v", got)
	}
	m := got.Messages[0]
	if !m.Starred || !m.Unread || m.Body != old.Body || m.AISummary == nil || m.AISummary.Text != "Order" || len(m.Attachments) != 1 || m.GmailUID != 123 || m.GmailValidity != 7 {
		t.Fatal("backfill changed the message or lost metadata")
	}
	if d := s.read(); d.localIndex(popAddress, "social", newMail.ID) < 0 || d.localIndex(popAddress, "promotions", old.ID) >= 0 {
		t.Fatal("wrong offline classification")
	}
	if len(m.AISummary.Links) != 1 || m.AISummary.Links[0].Source == nil {
		t.Fatal("missing summary source")
	}
	src := m.AISummary.Links[0].Source
	q.ID, q.Folder = src.ID, src.Folder
	source := s.Read(ctx, q)
	if src.Folder != "social" || source.Error != "" || len(source.Messages) != 1 || source.Messages[0].Body != newMail.Body || !source.Messages[0].Unread {
		t.Fatal("could not open the cited email in its new category without marking it read")
	}
}

func TestGmailDeadlinePreservesPOPDelivery(t *testing.T) {
	s := letterDemo(t)
	server := mailbox.Account{Email: popAddress, Protocol: "pop3", Host: "pop.gmail.com", Port: 995}
	if r := s.storeAccount(server, "Gmail", accountSecret{Password: "fixture"}); r.Error != "" {
		t.Fatal(r.Error)
	}
	s.gmailLookup = func(context.Context, mailbox.Account, []mailbox.Message, uint32) (map[string]mailbox.GmailMatch, error) {
		t.Fatal("category query started without time to commit delivery")
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	q := MailQuery{Email: popAddress, Folder: "inbox"}
	got := s.list(ctx, q, func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
		return []mailbox.Message{popLetter(1)}, nil
	})
	if got.Warning != gmailWarning || got.Error != "" || len(got.Messages) != 1 {
		t.Fatalf("lost POP delivery: %+v", got)
	}
}

func TestGmailIMAPColdReadAndReclassification(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	const email = "reader@demo.invalid"
	addIMAPFixture(t, s, email, "imap.gmail.com")
	// A custom folder can keep a very old UID alive outside the recent
	// inbox. Its presence must not widen Gmail's category searches.
	folder := createMailFolder(t, s, email, "Projects")
	filed := imapFixture(email, "old")
	if err := s.changeMail(email, []mailbox.Message{filed}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if r := s.Move(ctx, MoveInput{Email: email, Folder: "inbox", ID: filed.ID, Destination: folder, Kind: "single"}); r.Error != "" {
		t.Fatal(r.Error)
	}
	filed = summary(filed)
	filed.Full = false
	original := imapFixture(email, "cold")
	preview := summary(original)
	preview.Full = false
	list := func(_ context.Context, _ mailbox.Account, source string, _ int, _ map[string]mailbox.Message) ([]mailbox.Message, error) {
		if source != "inbox" {
			t.Fatal("category treated as a physical folder")
		}
		return []mailbox.Message{preview, filed}, nil
	}
	category := "social"
	s.gmailLookup = func(_ context.Context, _ mailbox.Account, items []mailbox.Message, _ uint32) (map[string]mailbox.GmailMatch, error) {
		if len(items) != 1 || items[0].ID != original.ID {
			t.Fatal("old filed message in Gmail search")
		}
		if category == "" {
			return nil, errors.New("failed search")
		}
		return map[string]mailbox.GmailMatch{original.ID: {Category: category}}, nil
	}
	q := MailQuery{Email: email, Folder: "social", ID: original.ID, Peek: true, BodyFirst: true}
	if got := s.listWith(ctx, q, nil, list); got.Error != "" || len(got.Messages) != 1 {
		t.Fatalf("category list: %+v", got)
	}
	got := s.readWith(ctx, q, func(_ context.Context, _ mailbox.Account, folder, id string) (mailbox.Message, error) {
		if folder != "inbox" || id != original.ID {
			t.Fatal("wrong IMAP read")
		}
		return original, nil
	})
	if got.Error != "" || len(got.Messages) != 1 || got.Messages[0].Body != original.Body || got.Messages[0].Folder != "social" {
		t.Fatalf("cold read: %+v", got)
	}
	category = ""
	if got := s.listWith(ctx, q, nil, list); got.Warning != gmailWarning || len(got.Messages) != 1 {
		t.Fatalf("lost category during failed search: %+v", got)
	}
	category = "updates"
	if got := s.listWith(ctx, q, nil, list); got.Error != "" || len(got.Messages) != 0 {
		t.Fatalf("still in old category: %+v", got)
	}
	q.Folder, q.Cached = "updates", true
	if got := s.Read(ctx, q); got.Error != "" || len(got.Messages) != 1 || got.Messages[0].Body != original.Body {
		t.Fatalf("lost cached body: %+v", got)
	}
	if s.read().localIndex(email, folder, filed.ID) < 0 {
		t.Fatal("lost locally filed message during refresh")
	}
}

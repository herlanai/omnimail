package service

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestSummarySources(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	const email = "lin@example.com"
	q := MailQuery{Email: email, Folder: "inbox", ID: "ack"}
	message := func(id, folder, text string, refs ...string) mailbox.Message {
		m := imapFixture(email, id)
		m.HeaderID, m.ParentIDs, m.Folder, m.Body = id, refs, folder, text
		return m
	}
	// Only reply metadata connects messages. The subject is identical on
	// unrelated mail, and another account contains the missing reference.
	ack := message(q.ID, "inbox", "Thanks!", "other", "update")
	update := message("update", "inbox", "Moved to Thursday at 4.", "invite")
	invite := message("invite", "sent", "Meet on Tuesday.", "ack")
	if err := s.changeMail(email, []mailbox.Message{ack, update, invite, message("unrelated", "inbox", "unrelated")}, nil, func(d *store) {
		d.classify(email, update.ID, "subscriptions")
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.changeMail("studio@example.com", []mailbox.Message{message("other", "inbox", "private")}, nil, nil); err != nil {
		t.Fatal(err)
	}
	got := s.SummarySources(ctx, q)
	if got.Error != "" || len(got.Messages) != 2 || got.Messages[0].Body != update.Body || got.Messages[0].Folder != "subscriptions" ||
		got.Messages[1].Body != invite.Body || got.Messages[1].Folder != "sent" {
		t.Fatalf("unexpected sources: %+v", got)
	}
	for _, source := range got.Messages {
		peek := s.Read(ctx, MailQuery{Email: email, ID: source.ID, Folder: source.Folder, Peek: true, Cached: true})
		if peek.Error != "" || len(peek.Messages) != 1 || !peek.Messages[0].Unread || peek.Messages[0].HeaderID != source.HeaderID {
			t.Fatalf("cannot peek at source: %+v", peek)
		}
	}
	q.Folder = "sent"
	if got := s.SummarySources(ctx, q); got.Error == "" || len(got.Messages) != 0 {
		t.Fatal("accepted stale folder")
	}
}

func TestSummarySourceBoundaries(t *testing.T) {
	s := letterDemo(t)
	q := MailQuery{Email: "lin@example.com", Folder: "inbox", ID: "current"}
	current := imapFixture(q.Email, q.ID)
	var rows []mailbox.Message
	for _, key := range []string{"drafts", "trash", "junk", "large", "partial", "duplicate", "duplicate", "valid"} {
		m := imapFixture(q.Email, key+"-row")
		m.HeaderID = key
		switch key {
		case "large":
			m.Body = strings.Repeat("长", 20_000)
		case "partial":
			m.Full = false
		case "duplicate":
			if slices.Contains(current.ParentIDs, key) {
				m.ID += "2"
			}
		case "drafts", "trash", "junk":
			m.Folder = key
		}
		current.ParentIDs = append(current.ParentIDs, key)
		rows = append(rows, m)
	}
	if err := s.changeMail(q.Email, append(rows, current), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := s.SummarySources(t.Context(), q); got.Error != "" || len(got.Messages) != 1 || got.Messages[0].HeaderID != "valid" {
		t.Fatalf("accepted invalid source: %+v", got)
	}
}

func TestSummarySourcesLegacyIMAP(t *testing.T) {
	s := letterDemo(t)
	q := MailQuery{Email: "legacy@demo.invalid", Folder: "inbox", ID: "current"}
	addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
	parent, current := imapFixture(q.Email, "prior"), imapFixture(q.Email, q.ID)
	if err := s.changeMail(q.Email, []mailbox.Message{parent, current}, nil, nil); err != nil {
		t.Fatal(err)
	}
	refresh := s.listWith(t.Context(), q, nil, func(_ context.Context, _ mailbox.Account, _ string, _ int, known map[string]mailbox.Message) ([]mailbox.Message, error) {
		p, c := known[parent.ID], known[q.ID]
		p.Full, c.Full = false, false
		p.HeaderID, c.ParentIDs = "previous", []string{"previous"}
		return []mailbox.Message{p, c}, nil
	})
	if refresh.Error != "" {
		t.Fatal(refresh.Error)
	}
	if got := s.SummarySources(t.Context(), q); len(got.Messages) != 1 || got.Messages[0].Body != parent.Body {
		t.Fatal("did not enrich existing IMAP entries without replacing their bodies")
	}
}

package service

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestReloadRichBodyKeepsLocalMailState(t *testing.T) {
	s := letterDemo(t)
	q := MailQuery{Email: "reader@demo.invalid", Folder: "subscriptions", ID: "imap-14-0123456789abcdef0123456789abcdef", Reload: true, BodyFirst: true}
	addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
	m := imapFixture(q.Email, q.ID)
	m.Date = m.Date.UTC()
	m.Attachments[0].Data = base64.StdEncoding.EncodeToString(make([]byte, 192<<10))
	if err := s.changeMail(q.Email, []mailbox.Message{m}, nil, func(d *store) {
		d.classify(q.Email, q.ID, q.Folder)
	}); err != nil {
		t.Fatal(err)
	}
	s.OnMail = func(MailUpdate) { t.Fatal("reading fired a delivery event") }
	const rich = "<p style=\"background-color:navy;color:white\">Full layout</p>"
	var revision uint64
	result := s.readWith(t.Context(), q, func(_ context.Context, account mailbox.Account, folder, id string) (mailbox.Message, error) {
		if account.Email != q.Email || folder != "inbox" || id != m.ID {
			t.Fatal("wrong account, physical folder, or UID")
		}
		// A local flag changed while the fresh HTML was in flight.
		patch := summary(m)
		patch.Full, patch.Starred = false, true
		if err := s.changeMail(q.Email, []mailbox.Message{patch}, nil, nil); err != nil {
			t.Fatal(err)
		}
		revision = s.read().revision[q.Email]
		fresh := m
		fresh.Subject, fresh.Body, fresh.RichBody = "Other", "Other", rich
		fresh.Unread, fresh.Attachments = false, nil
		return fresh, nil
	})
	if result.Error != "" || len(result.Messages) != 1 {
		t.Fatal("reload failed", result.Error)
	}
	got := result.Messages[0]
	if got.RichBody != rich || got.Folder != q.Folder || !got.Unread || !got.Starred || !got.AttachmentsDeferred || len(got.Attachments) != 0 {
		t.Fatal("reload replaced current flags, lost the new layout or loaded large attachments")
	}
	if s.read().revision[q.Email] != revision {
		t.Fatal("reloading a fragment invalidated the folder refresh")
	}
	reopened := openDemo(t, s.dir)
	saved, err := reopened.cachedMessage(reopened.read(), q.Email, q.ID)
	m.RichBody, m.Starred = rich, true
	if err != nil || !reflect.DeepEqual(saved, m) {
		t.Fatal("reloaded layout was not saved or fields other than RichBody were overwritten", err)
	}
}

func TestReloadRichBodyInCustomFolder(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	const email = "reader@demo.invalid"
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	custom := createMailFolder(t, s, email, "Reports")
	m := imapFixture(email, "filed")
	if err := s.changeMail(email, []mailbox.Message{m}, nil, func(d *store) {
		d.classify(email, m.ID, custom)
	}); err != nil {
		t.Fatal(err)
	}
	q := MailQuery{Email: email, Folder: custom, ID: m.ID, Reload: true, BodyFirst: true}
	const rich = "<p>Updated layout</p>"
	res := s.readWith(ctx, q, func(_ context.Context, _ mailbox.Account, folder, id string) (mailbox.Message, error) {
		if folder != "inbox" || id != m.ID {
			t.Fatal("custom folder sent as a physical IMAP mailbox")
		}
		fresh := m
		fresh.RichBody = rich
		return fresh, nil
	})
	if res.Error != "" || len(res.Messages) != 1 || res.Messages[0].Folder != custom || res.Messages[0].RichBody != rich || !res.Messages[0].Unread {
		t.Fatal("custom folder lost its view, unread flag or reloaded HTML", res.Error)
	}
}

func TestReloadRichBodyRejectsUnsupportedQueries(t *testing.T) {
	s := popService(t)
	q := MailQuery{Email: "reader@demo.invalid", Folder: "inbox", ID: "full", Reload: true}
	addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
	m, preview := imapFixture(q.Email, q.ID), mailbox.Message{ID: "preview", Folder: "inbox"}
	if err := s.changeMail(q.Email, []mailbox.Message{m, preview}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{personal, popAddress} {
		if err := s.changeMail(email, []mailbox.Message{m}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, change := range []func(*MailQuery){
		func(r *MailQuery) { r.Email = personal },
		func(r *MailQuery) { r.Email = popAddress },
		func(r *MailQuery) { r.Cached = true },
		func(r *MailQuery) { r.ID = "missing" },
		func(r *MailQuery) { r.ID = preview.ID },
		func(r *MailQuery) { r.Folder = "sent" },
	} {
		r := q
		change(&r)
		if res := s.readWith(t.Context(), r, nil); res.Error == "" {
			t.Fatalf("unexpected reload: %+v", r)
		}
	}
}

func TestReloadRichBodyFailureRetainsCache(t *testing.T) {
	s := letterDemo(t)
	q := MailQuery{Email: "reader@demo.invalid", Folder: "inbox", ID: "imap-1-0123456789abcdef0123456789abcdef", Reload: true}
	addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
	m := imapFixture(q.Email, q.ID)
	m.Date = m.Date.UTC()
	if err := s.changeMail(q.Email, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, fail := range []func(*mailbox.Message) error{
		func(*mailbox.Message) error { return errors.New("offline") },
		func(r *mailbox.Message) error { r.ID = "wrong"; return nil },
		func(r *mailbox.Message) error { r.Folder = "sent"; return nil },
		func(r *mailbox.Message) error { r.Full = false; return nil },
		func(r *mailbox.Message) error { r.Warning = "truncated"; return nil },
		func(r *mailbox.Message) error { r.RichBody = ""; return nil },
	} {
		result := s.readWith(t.Context(), q, func(context.Context, mailbox.Account, string, string) (mailbox.Message, error) {
			fresh := m
			fresh.RichBody = "<div>Not for caching</div>"
			err := fail(&fresh)
			return fresh, err
		})
		if result.Error == "" {
			t.Fatal("invalid reload succeeded")
		}
		got, err := s.cachedMessage(s.read(), q.Email, q.ID)
		if err != nil || !reflect.DeepEqual(got, m) {
			t.Fatal("a failed reload changed the cached message", err)
		}
	}
	result := s.readWith(t.Context(), q, func(context.Context, mailbox.Account, string, string) (mailbox.Message, error) {
		if r := s.Disconnect(t.Context(), RemoveInput{Email: q.Email}); r.Error != "" {
			t.Fatal(r.Error)
		}
		addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
		if err := s.changeMail(q.Email, []mailbox.Message{m}, nil, nil); err != nil {
			t.Fatal(err)
		}
		fresh := m
		fresh.RichBody = "<div>Stale account</div>"
		return fresh, nil
	})
	got, err := s.cachedMessage(s.read(), q.Email, q.ID)
	if result.Error != missingAccount || err != nil || !reflect.DeepEqual(got, m) {
		t.Fatal("reloaded layout crossed account generations")
	}
}

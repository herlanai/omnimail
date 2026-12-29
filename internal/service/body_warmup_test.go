package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type heldBatch struct {
	items   []mailbox.Message
	release chan struct{}
	closed  chan struct{}
}

func (b *heldBatch) IDs() []string {
	var ids []string
	for _, m := range b.items {
		ids = append(ids, m.ID)
	}
	return ids
}

func (b *heldBatch) Fetch(ctx context.Context) ([]mailbox.Message, error) {
	select {
	case <-b.release:
		return b.items, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (b *heldBatch) Close() { close(b.closed) }

func holdWarmup(t *testing.T, s *Service, email string, items ...mailbox.Message) *heldBatch {
	t.Helper()
	t.Cleanup(s.StopBodyWarmups)
	b := &heldBatch{items, make(chan struct{}), make(chan struct{})}
	if !s.startBodyWarmup(s.read(), email, "inbox", b) || s.startBodyWarmup(s.read(), email, "inbox", b) {
		t.Fatal("expected only one prefetch in this folder")
	}
	return b
}

func TestBodyWarmupMergesLatestFlagsAndSkipsRemoved(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	a, b, c := imapFixture(email, "a"), imapFixture(email, "b"), imapFixture(email, "c")
	index := []mailbox.Message{summary(a), summary(b), summary(c)}
	for i := range index {
		index[i].Full = false
	}
	if err := s.changeMail(email, index, nil, nil); err != nil {
		t.Fatal(err)
	}
	batch := holdWarmup(t, s, email, a, b, c)
	index[0].Starred, index[0].Unread = true, false
	c.Body = "Already loaded by the reader"
	if err := s.changeMail(email, []mailbox.Message{index[0], c}, []string{b.ID}, func(next *store) { next.classify(email, a.ID, "subscriptions") }); err != nil {
		t.Fatal(err)
	}
	d := s.read()
	owner, _ := d.account(email)
	q := MailQuery{Email: email, Folder: "subscriptions", ID: a.ID, BodyFirst: true}
	close(batch.release)
	// Use a stale summary snapshot as if the click overlapped the background fetch.
	got, err := s.message(t.Context(), d, owner, q, func(context.Context, mailbox.Account, string, string) (mailbox.Message, error) {
		return mailbox.Message{}, errors.New("unexpected second IMAP request")
	})
	if err != nil || got.Body != a.Body || got.Unread || !got.Starred || !slices.Equal(got.Attachments, a.Attachments) {
		t.Fatalf("did not reuse warmed message with current flags: %v", err)
	}
	<-batch.closed
	if d.revision[email] != s.read().revision[email] {
		t.Fatal("background hydration invalidated an in-flight folder refresh")
	}
	d = s.read()
	if d.localIndex(email, "inbox", b.ID) >= 0 {
		t.Fatal("prefetch resurrected a removed UID")
	}
	if m, err := s.cachedMessage(d, email, c.ID); err != nil || m.Body != c.Body {
		t.Fatal("prefetch replaced an existing body")
	}
}

func TestStopBodyWarmupsAndCachedMiss(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	m := imapFixture(email, "waiting")
	row := summary(m)
	row.Full = false
	if err := s.changeMail(email, []mailbox.Message{row}, nil, nil); err != nil {
		t.Fatal(err)
	}
	b := holdWarmup(t, s, email, m)
	d := s.read()
	a, _ := d.account(email)
	q := MailQuery{Email: email, Folder: "inbox", ID: m.ID, Cached: true}
	if _, err := s.message(t.Context(), d, a, q, nil); err == nil || err.Error() != staleMessage {
		t.Fatal("cache-only request should not fetch an incomplete message")
	}
	s.StopBodyWarmups()
	select {
	case <-b.closed:
	default:
		t.Fatal("shutdown returned before releasing IMAP")
	}
	if s.startBodyWarmup(d, email, "inbox", b) {
		t.Fatal("started prefetch after shutdown")
	}
	if s.read().Messages[email][0].Full {
		t.Fatal("partial message promoted after cancellation")
	}
}

func TestWarmupCannotCrossAccountReplacements(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	old := imapFixture(email, "same-id")
	batch := holdWarmup(t, s, email, old)
	if r := s.Disconnect(t.Context(), RemoveInput{Email: email}); r.Error != "" {
		t.Fatal(r.Error)
	}
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	row := summary(old)
	row.Full = false
	if err := s.changeMail(email, []mailbox.Message{row}, nil, nil); err != nil {
		t.Fatal(err)
	}
	close(batch.release)
	<-batch.closed
	if s.read().Messages[email][0].Full {
		t.Fatal("body from disconnected account appeared in the replacement mailbox")
	}
}

func TestOverlappingReadsShareIMAPAndCancelIndependently(t *testing.T) {
	const email = "reader@demo.invalid"
	s := letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	m := imapFixture(email, "selected")
	row := summary(m)
	row.Full = false
	if err := s.changeMail(email, []mailbox.Message{row}, nil, nil); err != nil {
		t.Fatal(err)
	}
	d := s.read()
	account, _ := d.account(email)
	q := MailQuery{Email: email, Folder: m.Folder, ID: m.ID}
	started, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := s.message(t.Context(), d, account, q, func(context.Context, mailbox.Account, string, string) (mailbox.Message, error) {
			close(started)
			<-finish
			return m, nil
		})
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("first read never reached IMAP: %v", err)
	}
	joined, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := s.message(joined, d, account, q, func(context.Context, mailbox.Account, string, string) (mailbox.Message, error) {
		return mailbox.Message{}, errors.New("opened another connection")
	})
	close(finish)
	if primary := <-done; primary != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("primary read: %v, waiter: %v", primary, err)
	}
	q.Cached = true
	if got := s.Read(t.Context(), q); len(got.Messages) != 1 || got.Messages[0].Body != m.Body {
		t.Fatal("cancelling a duplicate read interrupted the original download")
	}
}

func TestReadDefersOnlyLargeAttachments(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	l := sampleLetter()
	l.Attachments[0].Data = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("X"), 256<<10))
	receipt := s.Compose(ctx, WriteInput{Letter: &l})
	if receipt.Error != "" {
		t.Fatal(receipt.Error)
	}
	q := MailQuery{Email: l.From, Folder: "drafts", ID: receipt.ID, BodyFirst: true}
	first := s.Read(ctx, q)
	if first.Error != "" || first.Download != "" || len(first.Messages) != 1 {
		t.Fatalf("expected an inline body: %s", first.Error)
	}
	m := first.Messages[0]
	if m.Body != l.Body || !m.AttachmentsDeferred || len(m.Attachments) != 0 {
		t.Fatal("did not defer large attachment")
	}
	if err := s.changeMail(l.From, []mailbox.Message{m}, nil, nil); err == nil {
		t.Fatal("accepted an incomplete draft as a replacement")
	}
	q.BodyFirst, q.Cached, q.Peek = false, true, true
	r := s.Read(ctx, q)
	if r.Error != "" || len(r.Messages) != 1 || r.Messages[0].AttachmentsDeferred || !slices.Equal(r.Messages[0].Attachments, l.Attachments) {
		t.Fatalf("lost attachment on cache-only second read: %s", r.Error)
	}
}

// Compare the reader's critical path against the full read used by exports
// and forwarding. Both modes use the same disk-backed draft and service RPC.
func BenchmarkReadCachedAttachment(b *testing.B) {
	s, err := New(b.TempDir(), false)
	if err != nil {
		b.Fatal(err)
	}
	l := sampleLetter()
	l.Attachments[0].Data = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("x"), 4<<20))
	receipt := s.Compose(b.Context(), WriteInput{Letter: &l})
	if receipt.Error != "" {
		b.Fatal(receipt.Error)
	}
	for _, mode := range []string{"Full", "BodyFirst"} {
		b.Run(mode, func(b *testing.B) {
			q := MailQuery{Email: l.From, Folder: "drafts", ID: receipt.ID, BodyFirst: mode == "BodyFirst"}
			b.ReportAllocs()
			for b.Loop() {
				r := s.Read(b.Context(), q)
				if r.Error != "" {
					b.Fatal(r.Error)
				}
				if q.BodyFirst {
					if len(r.Messages) != 1 || r.Messages[0].Body != l.Body || !r.Messages[0].AttachmentsDeferred {
						b.Fatal("missing body")
					}
				} else {
					if r.Download == "" {
						b.Fatal("expected a chunked download")
					}
					for offset := 0; ; offset += 512 << 10 {
						part := s.Download(b.Context(), Part{Key: r.Download, Offset: offset})
						if part.Error != "" {
							b.Fatal(part.Error)
						}
						if part.Done {
							break
						}
					}
				}
			}
		})
	}
}

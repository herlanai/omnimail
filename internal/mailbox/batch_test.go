package mailbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func appendSized(t *testing.T, u *imapmemserver.User, n, size int, flags ...imap.Flag) {
	t.Helper()
	header := fmt.Sprintf("From: User <user@example.org>\r\nMessage-ID: <m%d@example.org>\r\nSubject: Number %d\r\nContent-Type: text/plain\r\n\r\n", n, n)
	raw := header + strings.Repeat("x", size-len(header))
	if _, err := u.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: time.Now(), Flags: flags}); err != nil {
		t.Fatal(err)
	}
}

func TestListForReadingColdAndWarm(t *testing.T) {
	type request struct {
		uid  bool
		set  string
		size int64
	}
	bodies := make(chan request, 16)
	a, user, _ := testIMAP(t, true, false, false, func(set imap.NumSet, opts *imap.FetchOptions) {
		_, uid := set.(imap.UIDSet)
		for _, section := range opts.BodySection {
			if !section.Peek || section.Partial == nil || section.Partial.Offset != 0 {
				t.Error("expected bounded BODY.PEEK[]")
				continue
			}
			bodies <- request{uid, set.String(), section.Partial.Size}
		}
	})
	for i, size := range []int{20000, 21000, 256<<10 + 1, 400, 22000, 23000, 24000, 25000, 26000} {
		if i == 4 {
			appendSized(t, user, i+1, size, imap.FlagSeen, imap.FlagFlagged)
		} else {
			appendSized(t, user, i+1, size)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	rows, cursor, batch, err := ListForReading(ctx, a, "inbox", 30, nil)
	cancel() // The list request is over. The caller still owns the connection.
	defer batch.Close()
	if err != nil || batch == nil || len(rows) != 9 || cursor.Count != 9 || cursor.UID != 9 || !rows[5].Full {
		t.Fatalf("unexpected list (%d), cursor %+v, batch %t: %v", len(rows), cursor, batch != nil, err)
	}
	if len(bodies) != 1 || <-bodies != (request{false, "1:9", previewBytes}) {
		t.Fatal("the list fetched more than previews")
	}
	want := []string{rows[0].ID, rows[1].ID, rows[2].ID, rows[3].ID, rows[4].ID, rows[7].ID}
	if !slices.Equal(batch.IDs(), want) {
		t.Fatal("planned a large, already complete, or older message")
	}
	full, err := batch.Fetch(t.Context())
	if err != nil || len(full) != len(want) || len(bodies) != 1 || <-bodies != (request{true, "2,5:9", 256 << 10}) {
		t.Fatalf("unexpected UID batch (%d): %v", len(full), err)
	}
	known := make(map[string]Message)
	for _, m := range rows {
		known[m.ID] = m
	}
	for i, m := range full {
		if m.ID != want[i] || !m.Full || len(m.Body) <= previewBytes || m.Unread != (i != 4) || m.Starred != (i == 4) {
			t.Errorf("wrong body or flags at index %d", i)
		}
		known[m.ID] = m
	}
	if _, err := batch.Fetch(t.Context()); err == nil {
		t.Error("reused a completed batch")
	}
	_, _, none, err := ListForReading(t.Context(), a, "inbox", 30, known)
	defer none.Close()
	if err != nil || none != nil || len(bodies) != 0 {
		t.Fatal("already cached bodies requested again")
	}
	// Even a small message may have only a preview from an older app version.
	known[rows[5].ID] = Message{Preview: "saved"}
	hot, _, next, err := ListForReading(t.Context(), a, "inbox", 30, known)
	defer next.Close()
	if err != nil || next == nil || !slices.Equal(next.IDs(), []string{rows[5].ID}) || len(bodies) != 0 || hot[5].Preview != "saved" || !hot[0].Unread {
		t.Fatal("missing warm-cache candidate or server marked a preview as seen")
	}
	got, err := next.Fetch(t.Context())
	if err != nil || len(got) != 1 || !got[0].Full || got[0].ID != rows[5].ID || len(bodies) != 1 || <-bodies != (request{true, "4", 256 << 10}) {
		t.Fatal("warm cache fetched the wrong UID")
	}
}

func TestReadingBatchSkipsOlderRetainedMessages(t *testing.T) {
	ctx := t.Context()
	a, u, _ := testServer(t, true)
	appendSized(t, u, 1, previewBytes+2000, imap.FlagFlagged)
	older := onlyMessage(t, a, "inbox")
	appendSized(t, u, 2, previewBytes+2000)
	known := map[string]Message{older.ID: older}
	retained := map[string]bool{older.ID: true}
	rows, cursor, batch, err := ListForReadingWithRetained(ctx, a, "inbox", 1, known, retained)
	defer batch.Close()
	if err != nil || len(rows) != 2 || cursor.UID != 2 || rows[1].ID != older.ID || !rows[1].Starred || rows[1].Preview != older.Preview {
		t.Fatalf("lost an older filed message or changed the checkpoint: %+v, %v", cursor, err)
	}
	if batch == nil || !slices.Equal(batch.IDs(), []string{rows[0].ID}) {
		t.Fatal("warmup must include only the recent unread body")
	}
	full, err := batch.Fetch(ctx)
	if err != nil || len(full) != 1 || full[0].ID != rows[0].ID || !full[0].Full || !full[0].Unread {
		t.Fatalf("body warmup failed after the retained UID check: %v", err)
	}
}

func TestBodyBatchBudgetAndValidation(t *testing.T) {
	a, u, _ := testIMAP(t, true, false, false, func(_ imap.NumSet, opts *imap.FetchOptions) {
		for _, part := range opts.BodySection {
			if part.Partial.Size == 256<<10 {
				// A short server response must not be persisted as complete.
				part.Partial.Size--
			}
		}
	})
	for i := 1; i <= 7; i++ {
		appendSized(t, u, i, 256<<10)
	}
	rows, _, b, err := ListForReading(t.Context(), a, "inbox", 30, nil)
	defer b.Close()
	if err != nil || b == nil || len(rows) != 7 || !slices.Equal(b.IDs(), []string{rows[0].ID, rows[1].ID, rows[2].ID, rows[3].ID}) {
		t.Fatal("expected the four newest messages within 1 MiB")
	}
	if got, err := b.Fetch(t.Context()); err != nil || len(got) != 0 {
		t.Fatalf("accepted truncated bodies: %v", err)
	}
}

func TestBodyBatchEligibility(t *testing.T) {
	b := &BodyBatch{sizes: make(map[string]int64)}
	f := folder{SelectData: &imap.SelectData{}}
	b.consider(f, "no-validity", 1, 128)
	f.UIDValidity = 42
	b.consider(f, "unsized", 2, 0)
	b.consider(f, "oversized", 3, (256<<10)+1)
	for uid := imap.UID(4); uid <= 8; uid++ {
		b.consider(f, fmt.Sprint(uid), uid, 256<<10)
		b.consider(f, "duplicate", uid, 256<<10)
	}
	if !slices.Equal(b.IDs(), []string{"4", "5", "6", "7"}) || b.bytes != 1<<20 {
		t.Fatalf("unexpected candidates: %v (%d bytes)", b.IDs(), b.bytes)
	}
}

func TestBodyBatchRejectsStaleIdentityAndSize(t *testing.T) {
	// A scripted IMAP peer can return inconsistent metadata, unlike the
	// regular in-memory mail store. Only UID 1 remains valid in both replies.
	client, server := net.Pipe()
	server.SetDeadline(time.Now().Add(5 * time.Second))
	go func() {
		defer server.Close()
		p := textproto.NewConn(server)
		p.PrintfLine("* PREAUTH [CAPABILITY IMAP4rev1] ready")
		for pass := range 2 {
			cmd, err := p.ReadLine()
			if err != nil {
				return
			}
			tag, _, _ := strings.Cut(cmd, " ")
			for uid := 1; uid <= 3; uid++ {
				id, raw := uid, "Subject: hello\r\n\r\nhello"
				if pass == 1 && uid == 2 {
					id++
				}
				if pass == 1 && uid == 3 {
					raw += "!"
				}
				body := raw
				if pass == 0 {
					body = body[:8]
				}
				p.PrintfLine(`* %d FETCH (UID %d RFC822.SIZE %d FLAGS () ENVELOPE (NIL "hello" NIL NIL NIL NIL NIL NIL NIL "<m%d@example.org>") BODY[]<0> {%d}`+"\r\n%s)", uid, uid, len(raw), id, len(body), body)
			}
			p.PrintfLine("%s OK done", tag)
		}
	}()
	s := &session{Client: imapclient.New(client, nil), stop: func() { client.Close() }}
	b := &BodyBatch{session: s, cancel: func() {}, sizes: make(map[string]int64)}
	defer b.Close()
	if err := s.WaitGreeting(); err != nil {
		t.Fatal(err)
	}
	f := folder{key: "inbox", name: "INBOX", SelectData: &imap.SelectData{UIDValidity: 42}}
	rows, err := s.fetch(f, imap.SeqSetNum(1, 2, 3), previewBytes, map[string]Message{}, nil, b)
	if err != nil || len(rows) != 3 {
		t.Fatal(err)
	}
	got, err := b.Fetch(t.Context())
	if err != nil || len(got) != 1 || got[0].ID != rows[2].ID || got[0].Body != "hello" {
		t.Fatalf("wrong batch result for inconsistent UID responses: %+v %v", got, err)
	}
}

func TestListForReadingCancellation(t *testing.T) {
	for _, phase := range []string{"list", "fetch", "close"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a, u, _ := testIMAP(t, true, false, false, func(set imap.NumSet, _ *imap.FetchOptions) {
				_, uid := set.(imap.UIDSet)
				if phase == "list" || uid {
					cancel()
				}
			})
			appendSized(t, u, 1, 22000)
			_, _, b, err := ListForReading(ctx, a, "inbox", 30, nil)
			defer b.Close()
			if phase == "list" {
				if !errors.Is(err, context.Canceled) || b != nil {
					t.Fatalf("list cancellation: %v", err)
				}
				return
			}
			if err != nil || b == nil {
				t.Fatal(err)
			}
			if phase == "close" {
				b.Close()
				if _, err := b.Fetch(ctx); err == nil {
					t.Fatal("used a discarded connection")
				}
			} else if _, err := b.Fetch(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("fetch cancellation: %v", err)
			}
		})
	}
}

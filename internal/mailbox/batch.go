package mailbox

import (
	"context"
	"slices"
	"sync"

	"github.com/emersion/go-imap/v2"
)

const (
	batchWindow       = 8
	batchMessageBytes = 256 << 10
	batchTotalBytes   = 1 << 20
)

// BodyBatch owns a single follow-up UID FETCH on the read-only list session.
// The caller must either Fetch or Close it.
type BodyBatch struct {
	session *session
	cancel  context.CancelFunc
	claim   sync.Once
	folder  folder
	ids     []string
	uids    imap.UIDSet
	sizes   map[string]int64
	bytes   int64
}

// ListForReading returns the usual cached list and cursor without waiting for
// full bodies. The optional batch includes older cache hits that lack a body.
func ListForReading(ctx context.Context, a Account, key string, limit int, known map[string]Message) ([]Message, InboxCursor, *BodyBatch, error) {
	return ListForReadingWithRetained(ctx, a, key, limit, known, nil)
}

// ListForReadingWithRetained validates older locally filed messages in the same
// read-only session. Only recent messages are eligible for body warmup.
func ListForReadingWithRetained(ctx context.Context, a Account, key string, limit int, known map[string]Message, retained map[string]bool) ([]Message, InboxCursor, *BodyBatch, error) {
	if err := ctx.Err(); err != nil {
		return nil, InboxCursor{}, nil, err
	}
	if known == nil {
		known = map[string]Message{}
	}
	// Forward list cancellation only until handoff. dialIncoming still bounds
	// the entire connection lifetime, including time waiting for the caller.
	held, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, cancel)
	b := &BodyBatch{cancel: cancel, sizes: make(map[string]int64)}
	items, cursor, err := list(held, a, key, limit, known, retained, b)
	stop()
	if ctx.Err() != nil {
		b.Close()
		return nil, InboxCursor{}, nil, ctx.Err()
	}
	if err != nil || len(b.ids) == 0 {
		b.Close()
		return items, cursor, nil, err
	}
	return items, cursor, b, nil
}

func (b *BodyBatch) consider(f folder, id string, uid imap.UID, size int64) {
	if f.UIDValidity == 0 || size <= 0 || size > batchMessageBytes || b.bytes+size > batchTotalBytes || b.uids.Contains(uid) {
		return
	}
	b.folder = f
	b.ids = append(b.ids, id)
	b.uids.AddNum(uid)
	b.sizes[id] = size
	b.bytes += size
}

func (b *BodyBatch) IDs() []string { return slices.Clone(b.ids) }

func (b *BodyBatch) takeSession() *session {
	var s *session
	b.claim.Do(func() { s, b.session = b.session, nil })
	return s
}

// Fetch closes the connection on return, including on cancellation. A stale,
// expunged, truncated or malformed message is omitted from the results.
func (b *BodyBatch) Fetch(ctx context.Context) ([]Message, error) {
	s := b.takeSession()
	if s == nil {
		return nil, errStale
	}
	defer s.close()
	defer b.cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, b.cancel)
	defer stop()
	items, err := s.fetch(b.folder, b.uids, batchMessageBytes, nil, nil, b)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return slices.DeleteFunc(items, func(m Message) bool { return !m.Full }), err
}

// Close can race with Fetch. Cancellation interrupts the socket, and exactly
// one of the two callers owns closing the IMAP client.
func (b *BodyBatch) Close() {
	if b == nil {
		return
	}
	b.cancel()
	if s := b.takeSession(); s != nil {
		s.close()
	}
}

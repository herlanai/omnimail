package service

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type bodyFolder struct{ email, owner, generation, folder string }

func bodyKey(d store, email, folder string) bodyFolder {
	return bodyFolder{email, d.cacheOwner(email), d.secretID(email), folder}
}

type bodyBatch interface {
	IDs() []string
	Fetch(context.Context) ([]mailbox.Message, error)
	Close()
}

type bodyWarmup struct {
	ids    []string
	done   chan struct{}
	cancel context.CancelFunc
}

type bodyWarmups struct {
	sync.Mutex
	active  map[bodyFolder]*bodyWarmup
	stopped bool
}

// Each folder gets at most one bounded follow-up on its existing connection.
// The list has already been committed. Failures must never fail a list or
// change its sync checkpoint, new-mail notifications or unread flags.
func (s *Service) startBodyWarmup(d store, email, folder string, batch bodyBatch) bool {
	key := bodyKey(d, email, folder)
	w := &s.warming
	w.Lock()
	defer w.Unlock()
	if w.stopped || w.active[key] != nil {
		return false
	}
	if w.active == nil {
		w.active = make(map[bodyFolder]*bodyWarmup)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	job := &bodyWarmup{batch.IDs(), make(chan struct{}), cancel}
	w.active[key] = job
	go func() {
		defer func() {
			cancel()
			batch.Close()
			w.Lock()
			delete(w.active, key)
			close(job.done)
			w.Unlock()
		}()
		items, err := batch.Fetch(ctx)
		if err != nil || ctx.Err() != nil || len(items) == 0 {
			return
		}
		s.storeWarmBodies(ctx, key, job.ids, items)
	}()
	return true
}

// Filling in immutable IMAP content does not change the folder membership,
// flags or order. Do not advance the account revision here: that would discard
// a simultaneous list refresh (including new mail in a different folder).
func (s *Service) storeWarmBodies(ctx context.Context, key bodyFolder, ids []string, items []mailbox.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, email := s.data, key.email
	if ctx.Err() != nil || d.cacheFailed[email] || bodyKey(d, email, key.folder) != key {
		return
	}
	index := slices.Clone(d.Messages[email])
	var put []mailbox.Message
	for _, m := range items {
		if !m.Full || m.Folder != key.folder || !slices.Contains(ids, m.ID) {
			continue
		}
		// Physical INBOX also contains promotions and subscriptions.
		for i, row := range index {
			if row.ID == m.ID && row.Folder == key.folder && !row.Full {
				m.Unread, m.Starred, m.GmailCategory = row.Unread, row.Starred, row.GmailCategory
				put = append(put, m)
				index[i] = summary(m)
				break
			}
		}
	}
	if len(put) == 0 {
		return
	}
	db, err := s.openCache(d, email)
	if err != nil {
		return
	}
	defer db.Close()
	if err := db.Apply(put, nil); err != nil {
		return
	}
	s.data.Messages = maps.Clone(d.Messages)
	s.data.Messages[email] = index
}

func (w *bodyWarmups) wait(ctx context.Context, key bodyFolder, id string) {
	w.Lock()
	job := w.active[key]
	w.Unlock()
	if job == nil || !slices.Contains(job.ids, id) {
		return
	}
	// Do not put an interactive click behind a stalled speculative transfer.
	select {
	case <-ctx.Done():
	case <-job.done:
	case <-time.After(300 * time.Millisecond):
	}
}

// StopBodyWarmups drains the workers before the workspace lock is released.
func (s *Service) StopBodyWarmups() {
	w := &s.warming
	w.Lock()
	w.stopped = true
	var pending []chan struct{}
	for _, job := range w.active {
		job.cancel()
		pending = append(pending, job.done)
	}
	w.Unlock()
	for _, done := range pending {
		<-done
	}
}

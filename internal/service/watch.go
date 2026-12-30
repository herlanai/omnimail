package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

// Only the account, count and opaque message ID reach the webview. The
// system alert and its click target are constructed by the local watcher.
type MailUpdate struct {
	Email          string          `json:"email"`
	NewCount       int             `json:"newCount"`
	LatestID       string          `json:"latestId,omitempty"`
	Latest         mailbox.Message `json:"-"`
	Prefs          Prefs           `json:"-"`
	NotificationID string          `json:"-"`
}

type checkpoint struct {
	Validity uint32
	UID      uint32
	// First-sync UIDLs that didn't fit the first POP batch.
	Backlog map[string]bool `json:",omitempty"`
}

type inboxSync struct {
	source          string
	pop             bool
	popIDs          []string
	downloaded      []string
	cursor          mailbox.InboxCursor
	candidates      []mailbox.Message
	changed, stale  bool
	categoryWarning string
	update          MailUpdate
}

func newSync(d store, email string) *inboxSync {
	a := d.Servers[email]
	// Changing the password must not reset the checkpoint. Moving to
	// another mail server must never inherit an unrelated UID sequence.
	source := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s", a.Host, a.Port, a.Username))))
	return &inboxSync{source: source, pop: protocol(a) == "pop3", update: MailUpdate{Email: email}}
}

func (r *inboxSync) consider(d store, m mailbox.Message) {
	if m.Unread && d.inView(r.update.Email, "inbox", m) && d.arrivalFolder(r.update.Email, m) == "" {
		r.candidates = append(r.candidates, listSummary(m))
	}
}

func (r *inboxSync) advance(raw string) (string, error) {
	var old checkpoint
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &old); err != nil {
			return "", err
		}
	}
	next := checkpoint{Validity: r.cursor.Validity, UID: r.cursor.UID}
	if r.pop {
		if raw == "" && len(r.popIDs) > 0 {
			next.Backlog = make(map[string]bool, len(r.popIDs))
			for _, id := range r.popIDs {
				next.Backlog[id] = true
			}
		} else {
			next.Backlog = old.Backlog
		}
	} else if next.Validity == old.Validity {
		next.UID = max(old.UID, next.UID)
	}
	for _, m := range r.candidates {
		if raw == "" || old.Validity != next.Validity {
			continue
		}
		if r.pop {
			if old.Backlog[m.ID] {
				continue
			}
		} else if uid, ok := mailbox.InboxUID(m.ID); !ok || uid <= old.UID || next.Validity == 0 {
			continue
		}
		if r.update.NewCount == 0 {
			r.update.Latest = m
			r.update.LatestID = m.ID
		}
		r.update.NewCount++
	}
	if r.pop {
		for _, id := range r.downloaded {
			delete(next.Backlog, id)
		}
	}
	data, err := json.Marshal(next)
	return string(data), err
}

type refreshCall struct {
	done chan struct{}
	sync *inboxSync
	err  error
}

// UI refreshes and background listeners share a fetch per account generation
// and physical folder. No account lock is held during network I/O.
func (s *Service) syncFolder(ctx context.Context, d store, email, folder string, fetch popFetcher, list imapLister) (*inboxSync, error) {
	key := struct{ secret, folder string }{d.secretID(email), folder}
	call := &refreshCall{done: make(chan struct{}), sync: newSync(d, email)}
	if value, loaded := s.inflight.LoadOrStore(key, call); loaded {
		other := value.(*refreshCall)
		select {
		case <-other.done:
			return other.sync, other.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	defer s.inflight.Delete(key)
	defer close(call.done)
	r := call.sync
	if r.pop {
		call.err = s.downloadPOP(ctx, d, email, fetch, r)
	} else {
		call.err = s.refreshIMAP(ctx, d, email, folder, list, r)
	}
	if call.err == nil && r.changed && s.OnMail != nil {
		current := s.read()
		if sameAccount(d, current, email) {
			r.update.Prefs = current.Prefs
			if r.update.LatestID != "" {
				r.update.NotificationID = current.notificationID(email, r.update.LatestID)
			}
			s.OnMail(r.update)
		}
	}
	return r, call.err
}

func (s *Service) wakeWatcher() {
	select {
	case s.accountsChanged <- struct{}{}:
	default:
	}
}

// Watch owns one cancellable worker per configured mailbox. A new secret ID
// means edited connection settings, even when the address stays the same.
func (s *Service) Watch(ctx context.Context) {
	s.watch(ctx, s.watchAccount)
}

func (s *Service) watch(ctx context.Context, run func(context.Context, string, string)) {
	workers := map[string]context.CancelFunc{}
	var wg sync.WaitGroup
	defer func() {
		for _, cancel := range workers {
			cancel()
		}
		wg.Wait()
	}()
	for ctx.Err() == nil {
		d := s.read()
		active := map[string]string{}
		for _, a := range d.Accounts {
			if !a.Local && !a.Google && !d.cacheFailed[a.Email] && d.Servers[a.Email].Host != "" {
				active[d.secretID(a.Email)] = a.Email
			}
		}
		for key, cancel := range workers {
			if _, ok := active[key]; !ok {
				cancel()
				delete(workers, key)
			}
		}
		for key, email := range active {
			if workers[key] != nil {
				continue
			}
			worker, cancel := context.WithCancel(ctx)
			workers[key] = cancel
			wg.Go(func() { run(worker, email, key) })
		}
		select {
		case <-ctx.Done():
			return
		case <-s.accountsChanged:
		}
	}
}

func (s *Service) watchAccount(ctx context.Context, email, key string) {
	retry := 30 * time.Second
	for ctx.Err() == nil {
		d := s.read()
		if d.secretID(email) != key || d.cacheFailed[email] {
			return
		}
		request, cancel := context.WithTimeout(ctx, 90*time.Second)
		result, err := s.syncFolder(request, d, email, "inbox", nil, nil)
		cancel()
		if ctx.Err() != nil {
			return
		}
		var delay time.Duration
		switch {
		case err != nil:
			delay = retry
			retry = min(2*retry, 5*time.Minute)
		case result.stale:
			delay = time.Second
		case result.pop:
			retry = 30 * time.Second
			delay = 5 * time.Minute
		default:
			retry = 30 * time.Second
			wait, stop := context.WithTimeout(ctx, time.Minute)
			server, err := s.credentials(wait, d, email)
			if err == nil {
				err = mailbox.WaitForArrival(wait, server, result.cursor)
			}
			stop()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				// Includes servers without IDLE and early disconnects.
				delay = 30 * time.Second
			}
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
	}
}

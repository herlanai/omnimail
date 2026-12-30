package service

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/mailbox"
)

const imapOffline = "IMAP 同步失败，正在显示本机邮件"

type imapLister func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error)
type imapReader func(context.Context, mailbox.Account, string, string) (mailbox.Message, error)

func (d store) retainedInbox(email string, known map[string]mailbox.Message) map[string]bool {
	if len(d.Folders[email]) == 0 {
		return nil
	}
	folders := make(map[string]bool, len(d.Folders[email]))
	for _, folder := range d.Folders[email] {
		folders[folder.ID] = true
	}
	retained := make(map[string]bool)
	for id := range known {
		if folders[d.Categories[email][id]] {
			retained[id] = true
		}
	}
	return retained
}

// The server owns each bounded IMAP folder window. Only a successful list
// can evict stale UIDs. Folder keys are part of the account-scoped ID, even
// when the server implements Starred as a search on INBOX.
func (s *Service) refreshIMAP(ctx context.Context, d store, email, source string, list imapLister, sync *inboxSync) error {
	server, err := s.credentials(ctx, d, email)
	if err != nil {
		return err
	}
	known := make(map[string]mailbox.Message)
	for _, m := range d.Messages[email] {
		if m.Folder == source {
			known[m.ID] = m
		}
	}
	limit := 50
	var retained map[string]bool
	if source == "inbox" {
		limit = 100
		retained = d.retainedInbox(email, known)
	}
	var fresh []mailbox.Message
	var batch *mailbox.BodyBatch
	if list == nil {
		fresh, sync.cursor, batch, err = mailbox.ListForReadingWithRetained(ctx, server, source, limit, known, retained)
		defer func() {
			if batch != nil {
				batch.Close()
			}
		}()
	} else {
		fresh, err = list(ctx, server, source, limit, known)
	}
	if err != nil {
		return err
	}
	var matches map[string]mailbox.GmailMatch
	if source == "inbox" && server.SupportsGmailCategories() {
		// Retained custom-folder UIDs can be years older than the current
		// window. Local filing already takes priority for those messages.
		window := fresh[:min(limit, len(fresh))]
		if len(retained) > 0 {
			window = slices.DeleteFunc(slices.Clone(window), func(m mailbox.Message) bool {
				return retained[m.ID]
			})
		}
		matches = s.gmailMatches(ctx, server, sync, window, nil)
	}
	s.write.Lock()
	defer s.write.Unlock()
	now := s.read()
	if !sameAccount(d, now, email) {
		return errors.New(missingAccount)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Moving into or out of a local folder changes the set to validate
	// without touching the cache revision. Never evict a newly filed row
	// using a fetch that did not request it.
	if d.revision[email] != now.revision[email] || source == "inbox" && !maps.Equal(retained, now.retainedInbox(email, known)) {
		sync.stale = true
		return nil
	}
	var put []mailbox.Message
	for _, m := range fresh {
		if m.Folder != source || m.ID == "" {
			return errors.New(staleMessage)
		}
		old, ok := known[m.ID]
		m.GmailCategory = old.GmailCategory
		setGmailMatch(&m, matches[m.ID])
		if ok {
			delete(known, m.ID)
			// An IMAP UID's contents are immutable. Avoid rewriting an
			// unchanged envelope and retain any body fetched on demand.
			if !m.Full && m.Starred == old.Starred && m.Unread == old.Unread && m.GmailCategory == old.GmailCategory &&
				m.HeaderID == old.HeaderID && slices.Equal(m.ParentIDs, old.ParentIDs) {
				continue
			}
			if !m.Full {
				m.Warning = old.Warning
			}
		} else if source == "inbox" {
			sync.consider(now, m)
		}
		put = append(put, m)
	}
	var remove []string
	for key := range known {
		remove = append(remove, key)
	}
	if source == "inbox" {
		err = s.commitMail(email, mailChange{put: put, remove: remove, inbox: sync})
		sync.changed = len(put)+len(remove) > 0
	} else {
		err = s.changeMail(email, put, remove, nil)
	}
	if err != nil {
		return errors.New(diskError)
	}
	if batch != nil && s.startBodyWarmup(now, email, source, batch) {
		batch = nil // The worker now owns the list connection.
	}
	return nil
}

// A previous sanitizer may have discarded styles or links that cannot be
// recovered from SQLite. Only an explicit reload may fetch the original.
func (s *Service) reloadRichBody(ctx context.Context, d store, a Account, q MailQuery, read imapReader) (mailbox.Message, error) {
	email, source := a.Email, d.sourceFolder(a.Email, q.Folder)
	server, ok := d.Servers[email]
	pop := protocol(server) == "pop3"
	if q.Cached || a.Local || !ok || !pop && protocol(server) != "imap" {
		return mailbox.Message{}, errors.New(invalidAction)
	}
	if d.cacheFailed[email] {
		return mailbox.Message{}, errors.New(cacheError)
	}
	i := d.localIndex(email, q.Folder, q.ID)
	if source == "" || i < 0 || !d.Messages[email][i].Full {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	storedFolder := d.Messages[email][i].Folder
	if pop {
		// POP3 has only one remote maildrop. Junk, Trash, stars and custom
		// folders are local views. Drafts and submitted copies have no UIDL.
		if !mailbox.IsPOPID(q.ID) || storedFolder != "inbox" && storedFolder != "junk" && storedFolder != "trash" {
			return mailbox.Message{}, errors.New(invalidAction)
		}
		source = "inbox"
	}
	server, err := s.credentials(ctx, d, email)
	if err != nil {
		return mailbox.Message{}, err
	}
	// ReadOriginal verifies the scoped IMAP UID or POP3 UIDL.
	remote, err := read(ctx, server, source, q.ID)
	if err != nil {
		return mailbox.Message{}, err
	}
	if remote.ID != q.ID || remote.Folder != source {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	if !remote.Full || remote.Warning != "" || remote.AttachmentsDeferred || strings.TrimSpace(remote.RichBody) == "" {
		return mailbox.Message{}, errors.New("邮件内容无法解析，请在原邮箱查看")
	}

	// Re-read the latest cache row after network I/O so concurrent flag edits
	// win. The fragment isn't in the summary index or the delivery checkpoint.
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.data
	if !sameAccount(d, now, email) {
		return mailbox.Message{}, errors.New(missingAccount)
	}
	if now.cacheFailed[email] {
		return mailbox.Message{}, errors.New(cacheError)
	}
	i = now.localIndex(email, q.Folder, q.ID)
	if i < 0 || !now.Messages[email][i].Full {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	db, err := s.openCache(now, email)
	if err != nil {
		return mailbox.Message{}, errors.New(cacheError)
	}
	defer db.Close()
	get := db.Get
	if q.BodyFirst {
		get = db.GetBody
	}
	m, err := get(q.ID)
	if err != nil || !m.Full || m.Folder != storedFolder || !now.inView(email, q.Folder, m) {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	if pop && !samePOPOriginal(m, remote) {
		return mailbox.Message{}, mailbox.ErrPOPOriginal
	}
	if err := ctx.Err(); err != nil {
		return mailbox.Message{}, err
	}
	if err := db.UpdateRichBody(q.ID, remote.RichBody); err != nil {
		return mailbox.Message{}, errors.New(diskError)
	}
	m.RichBody = remote.RichBody
	return m, nil
}

// A cache hit does not need credentials, a network connection, or the lock
// used by SMTP and other network writes. Both reader windows use this path.
func (s *Service) message(ctx context.Context, d store, a Account, q MailQuery, read imapReader) (mailbox.Message, error) {
	source := d.sourceFolder(a.Email, q.Folder)
	if source == "" || q.ID == "" {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	if d.cacheFailed[a.Email] {
		return mailbox.Message{}, errors.New(cacheError)
	}
	i := d.localIndex(a.Email, q.Folder, q.ID)
	if i >= 0 && !d.Messages[a.Email][i].Full && !d.localMail(a) && !q.Cached {
		// A list connection may already be returning this UID. Check again
		// even if its worker finished just before we looked up the batch.
		s.warming.wait(ctx, bodyKey(d, a.Email, source), q.ID)
		now := s.read()
		if !sameAccount(d, now, a.Email) {
			return mailbox.Message{}, errors.New(missingAccount)
		}
		d = now
		i = d.localIndex(a.Email, q.Folder, q.ID)
		if i < 0 {
			return mailbox.Message{}, errors.New(staleMessage)
		}
	}
	if i >= 0 && d.Messages[a.Email][i].Full {
		m, err := s.cachedContent(d, a.Email, q.ID, q.BodyFirst)
		if err == nil {
			if !d.inView(a.Email, q.Folder, m) {
				return mailbox.Message{}, errors.New(staleMessage)
			}
			return m, nil
		}
		if d.localMail(a) || q.Cached {
			return m, err
		}
	}
	if q.Cached || i < 0 && (d.folderIndex(a.Email, q.Folder) >= 0 || source == "inbox" && d.gmailCategories(a.Email)) {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	if d.localMail(a) {
		if i >= 0 {
			return mailbox.Message{}, popFileError
		}
		return mailbox.Message{}, errors.New(staleMessage)
	}
	// Two rapid opens, a preview window and a forward can all need the
	// same uncached UID. Only one connection should fetch it.
	key := struct {
		folder bodyFolder
		id     string
	}{bodyKey(d, a.Email, source), q.ID}
	call := &bodyCall{done: make(chan struct{})}
	if value, loaded := s.inflight.LoadOrStore(key, call); loaded {
		other := value.(*bodyCall)
		select {
		case <-ctx.Done():
			return mailbox.Message{}, ctx.Err()
		case <-other.done:
			if other.err != nil {
				return mailbox.Message{}, other.err
			}
			now := s.read()
			if !sameAccount(d, now, a.Email) {
				return mailbox.Message{}, errors.New(missingAccount)
			}
			q.Cached = true
			return s.message(ctx, now, a, q, read)
		}
	}
	defer s.inflight.Delete(key)
	defer close(call.done)
	m, err := s.fetchBody(ctx, d, a, q, source, read)
	call.err = err
	return m, err
}

type bodyCall struct {
	done chan struct{}
	err  error
}

func (s *Service) fetchBody(ctx context.Context, d store, a Account, q MailQuery, source string, read imapReader) (mailbox.Message, error) {
	server, err := s.credentials(ctx, d, a.Email)
	if err != nil {
		return mailbox.Message{}, err
	}
	m, err := read(ctx, server, source, q.ID)
	if err != nil {
		return mailbox.Message{}, err
	}
	s.write.Lock()
	defer s.write.Unlock()
	now := s.read()
	// FETCH returns the physical INBOX. Its cached Gmail category belongs
	// to the scoped UID and is not part of the downloaded MIME content.
	if source == "inbox" && now.gmailCategories(a.Email) {
		j := now.localIndex(a.Email, q.Folder, q.ID)
		if j < 0 {
			return mailbox.Message{}, errors.New(staleMessage)
		}
		m.GmailCategory = now.Messages[a.Email][j].GmailCategory
	}
	if !sameAccount(d, now, a.Email) || m.ID != q.ID || m.Folder != source || !now.inView(a.Email, q.Folder, m) {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	if d.revision[a.Email] != now.revision[a.Email] {
		j := now.localIndex(a.Email, q.Folder, q.ID)
		if j < 0 {
			return mailbox.Message{}, errors.New(staleMessage)
		}
		latest := now.Messages[a.Email][j]
		m.Unread, m.Starred = latest.Unread, latest.Starred
	}
	if ctx.Err() != nil {
		return mailbox.Message{}, ctx.Err()
	}
	m.Full = true
	if err := s.changeMail(a.Email, []mailbox.Message{m}, nil, nil); err != nil {
		return mailbox.Message{}, errors.New(diskError)
	}
	return m, nil
}

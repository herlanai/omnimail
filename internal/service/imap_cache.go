package service

import (
	"context"
	"errors"

	"github.com/herlanai/omnimail/internal/mailbox"
)

const imapOffline = "IMAP 同步失败，正在显示本机邮件"

type imapLister func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error)
type imapReader func(context.Context, mailbox.Account, string, string) (mailbox.Message, error)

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
	if source == "inbox" {
		limit = 100
	}
	var fresh []mailbox.Message
	if list == nil {
		fresh, sync.cursor, err = mailbox.ListWithCursor(ctx, server, source, limit, known)
	} else {
		fresh, err = list(ctx, server, source, limit, known)
	}
	if err != nil {
		return err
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
	// A newer operation (move, draft edit or another refresh) wins.
	if d.revision[email] != now.revision[email] {
		sync.stale = true
		return nil
	}
	var put []mailbox.Message
	for _, m := range fresh {
		if m.Folder != source || m.ID == "" {
			return errors.New(staleMessage)
		}
		if old, ok := known[m.ID]; ok {
			delete(known, m.ID)
			// An IMAP UID's contents are immutable. Avoid rewriting an
			// unchanged envelope and retain any body fetched on demand.
			if !m.Full && m.Starred == old.Starred && m.Unread == old.Unread {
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
		err = s.commitMail(email, put, remove, nil, sync)
		sync.changed = len(put)+len(remove) > 0
	} else {
		err = s.changeMail(email, put, remove, nil)
	}
	if err != nil {
		return errors.New(diskError)
	}
	return nil
}

// A cache hit does not need credentials, a network connection, or the lock
// used by SMTP and other network writes. Both reader windows use this path.
func (s *Service) message(ctx context.Context, d store, a Account, q MailQuery, read imapReader) (mailbox.Message, error) {
	source := physicalFolder(q.Folder)
	if source == "" || q.ID == "" {
		return mailbox.Message{}, errors.New(staleMessage)
	}
	if d.cacheFailed[a.Email] {
		return mailbox.Message{}, errors.New(cacheError)
	}
	i := d.localIndex(a.Email, q.Folder, q.ID)
	if i >= 0 && d.Messages[a.Email][i].Full {
		m, err := s.cachedMessage(d, a.Email, q.ID)
		if err == nil {
			if !d.inView(a.Email, q.Folder, m) {
				return mailbox.Message{}, errors.New(staleMessage)
			}
			return m, nil
		}
		if d.localMail(a) {
			return m, err
		}
	}
	if d.localMail(a) {
		if i >= 0 {
			return mailbox.Message{}, popFileError
		}
		return mailbox.Message{}, errors.New(staleMessage)
	}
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

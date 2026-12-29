package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/herlanai/omnimail/internal/mailbox"
)

// Read a fresh snapshot without changing flags, even for local examples.
// A browser preview must never launch a desktop subprocess.
func (s *Service) Reader(ctx context.Context, q MailQuery) (mailbox.Message, Prefs, error) {
	d := s.read()
	a, ok := d.account(q.Email)
	if s.desktop && ok && q.ID != "" {
		m, err := s.message(ctx, d, a, q, mailbox.Read)
		return m, d.Prefs, err
	}
	return mailbox.Message{}, d.Prefs, errors.New(staleMessage)
}

// The cache owner survives restarts, but changes if an account is removed
// and added again. Both IMAP and POP message IDs are already opaque.
func (d store) notificationID(email, id string) string {
	return fmt.Sprintf("mail-%x:%s", sha256.Sum256([]byte(d.cacheOwner(email))), id)
}

// OpenNotification only accepts a message still present in this mailbox.
// Never use the selected account, list order, or a remote UID as a fallback.
func (s *Service) OpenNotification(ctx context.Context, identifier string, open func(mailbox.Message, Prefs) error) error {
	d := s.read()
	_, id, ok := strings.Cut(identifier, ":")
	if !s.desktop || !ok || id == "" || len(id) > 256 {
		return errors.New(staleMessage)
	}
	for _, a := range d.Accounts {
		if a.Local || a.Google || d.notificationID(a.Email, id) != identifier {
			continue
		}
		q := MailQuery{Email: a.Email, Folder: "inbox", ID: id, BodyFirst: true}
		if d.localIndex(a.Email, q.Folder, id) < 0 {
			break
		}
		m, err := s.message(ctx, d, a, q, mailbox.Read)
		if err != nil {
			return err
		}
		now := s.read()
		if m.ID != id || !sameAccount(d, now, a.Email) || now.localIndex(a.Email, q.Folder, id) < 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := open(m, now.Prefs); err != nil {
			return err
		}
		// Only acknowledge Seen after the standalone reader signals readiness.
		if m.Unread {
			action := ActionInput{Email: a.Email, Folder: q.Folder, ID: id, Action: "read"}
			if status := s.actionFrom(ctx, now, action, mailbox.Action); status.Error != "" {
				return errors.New(status.Error)
			}
			if s.OnMail != nil {
				s.OnMail(MailUpdate{Email: a.Email})
			}
		}
		return nil
	}
	return errors.New(staleMessage)
}

package service

import (
	"context"
	"errors"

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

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
		if a.Local {
			if i := d.localIndex(a.Email, q.Folder, q.ID); i >= 0 {
				return d.Messages[a.Email][i], d.Prefs, nil
			}
		} else if source := physicalFolder(q.Folder); source != "" {
			server, err := s.credentials(ctx, d, a.Email)
			if err != nil {
				return mailbox.Message{}, d.Prefs, err
			}
			m, err := mailbox.Read(ctx, server, source, q.ID)
			if err != nil {
				return mailbox.Message{}, d.Prefs, err
			}
			if d.inView(a.Email, q.Folder, m) {
				return m, d.Prefs, nil
			}
		}
	}
	return mailbox.Message{}, d.Prefs, errors.New(staleMessage)
}

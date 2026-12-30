package service

import (
	"context"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type SaveSummaryInput struct {
	Email   string             `json:"email"`
	Folder  string             `json:"folder"`
	ID      string             `json:"id"`
	Date    time.Time          `json:"date"`
	Summary *mailbox.AISummary `json:"summary,omitempty"`
	Upload  string             `json:"upload,omitempty"`
}

// Persist only a result accepted by the active reader. A late or cancelled
// model response must not silently overwrite a newer summary. Mailbox keys
// stay on this local path, outside the writing request.
func (s *Service) SaveSummary(ctx context.Context, r SaveSummaryInput) Status {
	if r.Upload != "" {
		r.Summary = uploaded[mailbox.AISummary](ctx, s, r.Upload)
	}
	if r.Summary == nil || !r.Summary.Valid() {
		return Status{Error: "邮件摘要无效"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return Status{Error: actionCanceled}
	}
	d := s.data
	a, ok := d.account(r.Email)
	if !ok {
		return Status{Error: missingAccount}
	}
	if d.cacheFailed[a.Email] {
		return Status{Error: cacheError}
	}
	i := d.localIndex(a.Email, r.Folder, r.ID)
	if i < 0 || !d.Messages[a.Email][i].Full || !d.Messages[a.Email][i].Date.Equal(r.Date) {
		return Status{Error: staleMessage}
	}
	db, err := s.openCache(d, a.Email)
	if err != nil {
		return Status{Error: cacheError}
	}
	defer db.Close()
	if err := db.UpdateSummary(r.ID, r.Date, *r.Summary); err != nil {
		return Status{Error: diskError}
	}
	return Status{}
}

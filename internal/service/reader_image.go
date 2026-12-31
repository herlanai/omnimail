package service

import (
	"context"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type ImageQuery struct {
	Email  string `json:"email"`
	Folder string `json:"folder"`
	ID     string `json:"id"`
	URL    string `json:"url"`
}

type ImageResult struct {
	Data  string `json:"data,omitempty"`
	Error string `json:"error"`
}

func (s *Service) ReaderImage(ctx context.Context, q ImageQuery) ImageResult {
	return s.readerImage(ctx, q, mailbox.FetchRemoteImage)
}

func (s *Service) hasReaderImage(q ImageQuery) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.data
	if _, ok := d.account(q.Email); !ok || d.cacheFailed[q.Email] || d.localIndex(q.Email, q.Folder, q.ID) < 0 {
		return false
	}
	db, err := s.openCache(d, q.Email)
	if err != nil {
		return false
	}
	defer db.Close()
	return db.HasReaderImage(q.ID, q.URL)
}

// A request is scoped to one cached email. Release the store lock before
// contacting the image host and keep the result out of drafts and SQLite.
func (s *Service) readerImage(ctx context.Context, q ImageQuery, fetch func(context.Context, string) (string, error)) ImageResult {
	if ctx.Err() != nil || !mailbox.IsRemoteImageURL(q.URL) || !s.hasReaderImage(q) {
		return ImageResult{Error: staleMessage}
	}
	data, err := fetch(ctx, q.URL)
	if err != nil {
		return ImageResult{Error: "图片加载失败"}
	}
	return ImageResult{Data: data}
}

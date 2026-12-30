package service

import (
	"context"
	"maps"
	"slices"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type ReadFolderInput struct {
	Email  string `json:"email"`
	Folder string `json:"folder"`
}

type ReadFolderResult struct {
	Count int    `json:"count"`
	Error string `json:"error"`
}

func (s *Service) ReadFolder(ctx context.Context, r ReadFolderInput) ReadFolderResult {
	return s.readFolderWith(ctx, r, mailbox.MarkFolderRead)
}

// Select from the complete synced index, independent of list pages and search.
func (d store) unreadFolderIDs(email, folder string, only map[string]bool) map[string]bool {
	ids := make(map[string]bool)
	for _, m := range d.Messages[email] {
		if m.Unread && (only == nil || only[m.ID]) && d.inView(email, folder, m) {
			ids[m.ID] = true
		}
	}
	return ids
}

func (s *Service) readFolderWith(ctx context.Context, r ReadFolderInput, mark func(context.Context, mailbox.Account, string, []string) (map[string]bool, error)) ReadFolderResult {
	if ctx.Err() != nil {
		return ReadFolderResult{Error: actionCanceled}
	}
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return ReadFolderResult{Error: missingAccount}
	}
	// The Drafts badge counts all drafts, not unread messages.
	source := d.sourceFolder(a.Email, r.Folder)
	if source == "" || source == "drafts" {
		return ReadFolderResult{Error: invalidAction}
	}
	if d.cacheFailed[a.Email] {
		return ReadFolderResult{Error: cacheError}
	}
	ids := d.unreadFolderIDs(a.Email, r.Folder, nil)
	if len(ids) == 0 {
		return ReadFolderResult{}
	}
	local := d.localMail(a)
	if local {
		s.write.Lock()
		defer s.write.Unlock()
	} else {
		release := s.queueReadFlag(ctx, d.secretID(a.Email), slices.Collect(maps.Keys(ids))...)
		if release == nil {
			return ReadFolderResult{Error: actionCanceled}
		}
		defer release()
	}
	// Exclude rows moved or read while waiting, and never include newer arrivals.
	now := s.read()
	if !sameAccount(d, now, a.Email) {
		return ReadFolderResult{Error: missingAccount}
	}
	if now.sourceFolder(a.Email, r.Folder) != source {
		return ReadFolderResult{Error: invalidAction}
	}
	if ctx.Err() != nil {
		return ReadFolderResult{Error: actionCanceled}
	}
	ids = now.unreadFolderIDs(a.Email, r.Folder, ids)
	if len(ids) == 0 {
		return ReadFolderResult{}
	}
	var result ReadFolderResult
	if !local {
		server, err := s.credentials(ctx, now, a.Email)
		if err != nil {
			return ReadFolderResult{Error: err.Error()}
		}
		confirmed, err := mark(ctx, server, source, slices.Collect(maps.Keys(ids)))
		if err != nil {
			result.Error = err.Error()
		}
		if len(confirmed) == 0 {
			return result
		}
		for id := range ids {
			if !confirmed[id] {
				delete(ids, id)
			}
		}
		s.write.Lock()
		defer s.write.Unlock()
		now = s.read()
		if !sameAccount(d, now, a.Email) {
			return ReadFolderResult{Error: missingAccount}
		}
	}
	// Local Starred can span several folders. IMAP IDs belong to a single
	// source even if local filing changed during the round trip.
	put := make([]mailbox.Message, 0, len(ids))
	for _, m := range now.Messages[a.Email] {
		if m.Unread && ids[m.ID] && (local || m.Folder == source) {
			m.Unread, m.Full = false, false
			put = append(put, m)
		}
	}
	if len(put) == 0 {
		return result
	}
	if err := s.changeMail(a.Email, put, nil, nil); err != nil {
		if !local {
			return ReadFolderResult{Error: actionSaveError}
		}
		return ReadFolderResult{Error: diskError}
	}
	result.Count = len(put)
	return result
}

package service

import (
	"context"
	"maps"
	"slices"
	"strings"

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
	return s.readFolderWith(ctx, r, mailbox.MarkInboxRead)
}

// Select from the complete synced index, independent of list pages and search.
func (d store) unreadFolderIDs(email, folder string, only map[string]bool) map[string]bool {
	ids := make(map[string]bool)
	for _, m := range d.Messages[email] {
		if m.Folder == "inbox" && m.Unread && d.Categories[email][m.ID] == folder && (only == nil || only[m.ID]) {
			ids[m.ID] = true
		}
	}
	return ids
}

func (s *Service) readFolderWith(ctx context.Context, r ReadFolderInput, mark func(context.Context, mailbox.Account, []string) (map[string]bool, error)) ReadFolderResult {
	if ctx.Err() != nil {
		return ReadFolderResult{Error: actionCanceled}
	}
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return ReadFolderResult{Error: missingAccount}
	}
	if !strings.HasPrefix(r.Folder, "custom-") || d.folderIndex(a.Email, r.Folder) < 0 {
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
	if now.folderIndex(a.Email, r.Folder) < 0 {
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
		confirmed, err := mark(ctx, server, slices.Collect(maps.Keys(ids)))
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
	// Merge only the acknowledged flag on the current physical rows. Local
	// filing and star changes may have happened during the IMAP round trip.
	put := make([]mailbox.Message, 0, len(ids))
	for _, m := range now.Messages[a.Email] {
		if m.Folder == "inbox" && m.Unread && ids[m.ID] {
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

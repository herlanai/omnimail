package service

import (
	"context"
	"strconv"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type DeleteBatchInput struct {
	Email     string `json:"email"`
	Folder    string `json:"folder"`
	Scope     string `json:"scope"`
	Preview   bool   `json:"preview,omitempty"`
	Token     string `json:"token,omitempty"`
	Permanent bool   `json:"permanent,omitempty"`
}

type DeleteBatchResult struct {
	Count    int      `json:"count"`
	Token    string   `json:"token,omitempty"`
	Examples []string `json:"examples,omitempty"`
	Error    string   `json:"error"`
}

func (s *Service) DeleteBatch(ctx context.Context, r DeleteBatchInput) DeleteBatchResult {
	return s.deleteBatchWith(ctx, r, mailbox.DeleteBatch)
}

// The folder's full synchronized index is the selection, independent of the
// current list page and search. Local drafts may change without changing ID.
func (d store) deleteSelection(a Account, r DeleteBatchInput) ([]string, DeleteBatchResult) {
	var ids []string
	var result DeleteBatchResult
	var version string
	for _, m := range d.Messages[a.Email] {
		if r.Scope == "read" && m.Unread || r.Scope == "unread" && !m.Unread || !d.inView(a.Email, r.Folder, m) {
			continue
		}
		ids = append(ids, m.ID)
		if r.Preview && len(result.Examples) < 3 {
			result.Examples = append(result.Examples, shorten(m.Subject, 120))
		}
		if version == "" && m.Folder == "drafts" && d.localMail(a) {
			version = strconv.FormatUint(d.revision[a.Email], 10)
		}
	}
	result.Count = len(ids)
	result.Token = selectionToken(ids, "delete", d.cacheOwner(a.Email), d.secretID(a.Email), r.Folder, r.Scope, strconv.FormatBool(r.Permanent), version)
	return ids, result
}

func (s *Service) deleteBatchWith(ctx context.Context, r DeleteBatchInput, apply func(context.Context, mailbox.Account, string, []string, string) (map[string]string, error)) DeleteBatchResult {
	if ctx.Err() != nil {
		return DeleteBatchResult{Error: actionCanceled}
	}
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return DeleteBatchResult{Error: missingAccount}
	}
	email := a.Email
	source := d.systemFolder(email, r.Folder)
	validScope := r.Scope == "all" || (source != "drafts" && (r.Scope == "read" || r.Scope == "unread"))
	if source == "" || !validScope || r.Permanent != (source == "trash") {
		return DeleteBatchResult{Error: invalidAction}
	}
	if d.cacheFailed[email] {
		return DeleteBatchResult{Error: cacheError}
	}
	if r.Preview {
		_, preview := d.deleteSelection(a, r)
		return preview
	}
	local := d.localMail(a)
	if !local {
		// A pending mark-read operation may change the selected subset.
		ids, candidate := d.deleteSelection(a, r)
		if candidate.Token != r.Token {
			return DeleteBatchResult{Error: staleSelection}
		}
		release := s.queueReadFlag(ctx, d.secretID(email), ids...)
		if release == nil {
			return DeleteBatchResult{Error: actionCanceled}
		}
		defer release()
	}
	// As for a single move, serialize changes to folder membership and account
	// settings until the confirmed removals have been published locally.
	s.write.Lock()
	defer s.write.Unlock()
	now := s.read()
	if !sameAccount(d, now, email) {
		return DeleteBatchResult{Error: missingAccount}
	}
	ids, check := now.deleteSelection(a, r)
	if r.Token != check.Token {
		return DeleteBatchResult{Error: staleSelection}
	}
	if len(ids) == 0 {
		return DeleteBatchResult{Error: "未找到匹配邮件"}
	}
	if ctx.Err() != nil {
		return DeleteBatchResult{Error: actionCanceled}
	}
	var result DeleteBatchResult
	var confirmed map[string]string
	if !local {
		server, err := s.credentials(ctx, now, email)
		if err != nil {
			return DeleteBatchResult{Error: err.Error()}
		}
		confirmed, err = apply(ctx, server, source, ids, r.Scope)
		if err != nil {
			result.Error = err.Error()
		}
	}
	// Only reconcile IDs both previewed and acknowledged, including when a
	// later IMAP chunk failed. A missing COPYUID still confirms source removal.
	deleted := make(map[string]string, len(ids))
	for _, id := range ids {
		dest, ok := confirmed[id]
		if !local && !ok {
			continue
		}
		if r.Permanent {
			dest = ""
		} else if local {
			dest = id
		}
		deleted[id] = dest
	}
	if len(deleted) != len(ids) && result.Error == "" {
		result.Error = staleMessage
	}
	if len(deleted) == 0 {
		return result
	}
	if err := s.commitMail(email, now.deletionChange(email, deleted)); err != nil {
		if !local {
			return DeleteBatchResult{Count: len(deleted), Error: actionSaveError}
		}
		return DeleteBatchResult{Error: diskError}
	}
	result.Count = len(deleted)
	return result
}

func (d store) deletionChange(email string, deleted map[string]string) mailChange {
	batch := mailChange{deleted: deleted}
	for _, m := range d.Messages[email] {
		dest, ok := deleted[m.ID]
		if !ok {
			continue
		}
		if dest != m.ID {
			batch.remove = append(batch.remove, m.ID)
		}
		if dest != "" {
			m.ID, m.Folder = dest, "trash"
			batch.put = append(batch.put, m)
		}
	}
	batch.change = func(next *store) {
		for id := range deleted {
			delete(next.Categories[email], id)
			delete(next.Pins[email], id)
		}
		for i, chat := range next.Chats {
			if _, moved := deleted[chat.MessageID]; moved && chat.Email == email {
				next.Chats[i].MessageID = ""
				next.Chats[i].Saved = false
			}
		}
	}
	return batch
}

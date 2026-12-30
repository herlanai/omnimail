package service

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
)

// SummarySource is local reader data. WritingInput accepts only its Body,
// never a mailbox key, a header, or a model-selected message identifier.
type SummarySource struct {
	ID       string    `json:"id"`
	Folder   string    `json:"folder"`
	HeaderID string    `json:"headerId"`
	Date     time.Time `json:"date"`
	From     string    `json:"from"`
	Subject  string    `json:"subject"`
	Body     string    `json:"body"`
}

type SummarySourcesResult struct {
	Messages []SummarySource `json:"messages"`
	Error    string          `json:"error"`
}

// Gmail can reclassify an earlier email after the summary was saved. Resolve
// its current view on the decoded reader copy, keeping the stored identity.
func (d store) resolveSummaryFolders(email string, summary *mailbox.AISummary) {
	if summary == nil || !d.gmailCategories(email) {
		return
	}
	for _, link := range summary.Links {
		src := link.Source
		if src == nil || src.HeaderID == "" || d.sourceFolder(email, src.Folder) != "inbox" {
			continue
		}
		for i := range d.Messages[email] {
			m := &d.Messages[email][i]
			if m.ID == src.ID && m.Folder == "inbox" && m.HeaderID == src.HeaderID && m.Date.Equal(src.Date) {
				src.Folder = d.inboxCategory(email, *m)
				break
			}
		}
	}
}

// Follow only actual reply headers within this account. A matching subject
// is not evidence of a reply. Skip ambiguous IDs and break malformed cycles.
func ancestors(index []mailbox.Message, current mailbox.Message) []mailbox.Message {
	if len(current.ParentIDs) == 0 {
		return nil
	}
	byHeader := make(map[string]int)
	for i, m := range index {
		if m.HeaderID == "" || (m.Folder != "inbox" && m.Folder != "sent" && m.Folder != "starred") {
			continue
		}
		if old, ok := byHeader[m.HeaderID]; ok {
			// Starred on IMAP often mirrors a physical inbox message.
			if old < 0 || m.Folder == "starred" {
				continue
			}
			if index[old].Folder != "starred" {
				byHeader[m.HeaderID] = -1
				continue
			}
		}
		byHeader[m.HeaderID] = i
	}
	delete(byHeader, current.HeaderID)
	pending := slices.Clone(current.ParentIDs)
	var result []mailbox.Message
	for len(pending) > 0 && len(result) < compose.MaxEarlierMessages {
		last := len(pending) - 1
		id := pending[last]
		pending = pending[:last]
		i, ok := byHeader[id]
		if !ok || i < 0 {
			continue
		}
		delete(byHeader, id)
		m := index[i]
		if m.Full {
			result = append(result, m)
		}
		// ENVELOPE alone may have supplied just In-Reply-To. Walk the
		// next link even if the intermediate message has no cached body.
		pending = append(pending, m.ParentIDs...)
	}
	return result
}

func (s *Service) SummarySources(ctx context.Context, q MailQuery) SummarySourcesResult {
	d := s.read()
	a, ok := d.account(q.Email)
	if !ok {
		return SummarySourcesResult{Error: missingAccount}
	}
	email := a.Email
	i := d.localIndex(email, q.Folder, q.ID)
	if i < 0 {
		return SummarySourcesResult{Error: staleMessage}
	}
	index := d.Messages[email]
	parents := ancestors(index, index[i])
	if len(parents) == 0 {
		return SummarySourcesResult{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !sameAccount(d, s.data, email) || d.revision[email] != s.data.revision[email] {
		return SummarySourcesResult{Error: staleMessage}
	}
	db, err := s.openCache(d, email)
	if err != nil {
		return SummarySourcesResult{Error: cacheError}
	}
	defer db.Close()
	var result SummarySourcesResult
	remaining := 50 * 1024
	for _, m := range parents {
		if ctx.Err() != nil {
			return SummarySourcesResult{Error: actionCanceled}
		}
		body, err := db.PlainText(m.ID, remaining)
		if err != nil {
			return SummarySourcesResult{Error: cacheError}
		}
		if strings.TrimSpace(body) == "" {
			continue
		}
		folder := m.Folder
		if folder == "inbox" {
			folder = d.inboxCategory(email, m)
		}
		result.Messages = append(result.Messages, SummarySource{
			ID: m.ID, Folder: folder, HeaderID: m.HeaderID, Date: m.Date,
			From: shorten(m.From, 320), Subject: shorten(m.Subject, 180), Body: body,
		})
		remaining -= len(body)
	}
	return result
}

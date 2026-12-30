package service

import (
	"context"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

const gmailWarning = "Gmail 分类暂时无法同步，已保留上次分类"

type gmailLookup func(context.Context, mailbox.Account, []mailbox.Message, uint32) (map[string]mailbox.GmailMatch, error)

// Use the same snapshot and credentials as the delivery. No lock is held
// during network access. The caller rechecks the account before committing.
func (s *Service) gmailMatches(ctx context.Context, server mailbox.Account, sync *inboxSync, fresh, cached []mailbox.Message) map[string]mailbox.GmailMatch {
	if !server.SupportsGmailCategories() {
		return nil
	}
	items := make([]mailbox.Message, 0, len(fresh)+len(cached))
	seen := make(map[string]bool)
	for _, rows := range [][]mailbox.Message{fresh, cached} {
		for _, m := range rows {
			if m.Folder == "inbox" && !seen[m.ID] {
				items = append(items, summary(m))
				seen[m.ID] = true
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	// A slow category lookup must leave time to commit deliveries already
	// retrieved over POP/IMAP before the watcher's request expires.
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-3*time.Second))
		defer cancel()
		if ctx.Err() != nil {
			sync.categoryWarning = gmailWarning
			return nil
		}
	}
	lookup := s.gmailLookup
	if lookup == nil {
		lookup = mailbox.GmailCategories
	}
	matches, err := lookup(ctx, server, items, sync.cursor.Validity)
	if err != nil {
		sync.categoryWarning = gmailWarning
		return nil
	}
	return matches
}

func setGmailMatch(m *mailbox.Message, match mailbox.GmailMatch) bool {
	if match.Category == "" || m.GmailCategory == match.Category && m.GmailUID == match.UID && m.GmailValidity == match.Validity {
		return false
	}
	m.GmailCategory, m.GmailUID, m.GmailValidity = match.Category, match.UID, match.Validity
	return true
}

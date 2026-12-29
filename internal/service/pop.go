package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/herlanai/omnimail/internal/mailbox"
)

const popOffline = "POP3 收取失败，正在显示本机邮件"

type popFetcher func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error)

// The secret ID changes even when the same address is removed and added again.
func samePOP(before, after store, email string) bool {
	return after.Servers[email].Protocol == "pop3" &&
		before.secretID(email) == after.secretID(email) &&
		sameIncoming(before.Servers[email], after.Servers[email])
}

// Reject reused UIDLs if the original headers or visible body disagree. A
// missing Date header was replaced by the receipt time on the first download.
func samePOPOriginal(cached, remote mailbox.Message) bool {
	return (cached.From != "" || cached.Subject != "" || cached.Body != "") &&
		cached.From == remote.From && cached.FromName == remote.FromName && cached.To == remote.To && cached.Cc == remote.Cc && cached.Bcc == remote.Bcc &&
		cached.Subject == remote.Subject && cached.Body == remote.Body &&
		(remote.Date.IsZero() || remote.Date.Equal(cached.Date))
}

func (s *Service) downloadPOP(ctx context.Context, d store, email string, fetch popFetcher, sync *inboxSync) error {
	server, err := s.credentials(ctx, d, email)
	if err != nil {
		return err
	}
	known := make(map[string]bool)
	for _, m := range d.Messages[email] {
		if m.Full && strings.HasPrefix(m.ID, "pop-") {
			known[m.ID] = true
		}
	}
	var fresh []mailbox.Message
	if fetch == nil {
		fresh, err = mailbox.FetchPOPBatch(ctx, server, known, &sync.popIDs)
	} else {
		fresh, err = fetch(ctx, server, known)
	}
	if err != nil {
		return err
	}
	s.write.Lock()
	defer s.write.Unlock()
	current := s.read()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !samePOP(d, current, email) {
		return errors.New(missingAccount)
	}
	// Recover incomplete downloads while preserving local moves and flags.
	existing := make(map[string]mailbox.Message)
	for _, m := range current.Messages[email] {
		existing[m.ID] = m
	}
	var added []mailbox.Message
	for _, m := range fresh {
		if known[m.ID] {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !strings.HasPrefix(m.ID, "pop-") || len(m.ID) > 256 || m.Folder != "inbox" {
			return errors.New(staleMessage)
		}
		known[m.ID] = true
		if data, e := json.Marshal(m); e != nil || len(data) > maxTransfer {
			m = summary(m)
			m.Warning = "邮件过大，请在原邮箱查看完整正文和附件"
		}
		if old, ok := existing[m.ID]; ok {
			m.Folder, m.Unread, m.Starred = old.Folder, old.Unread, old.Starred
		} else {
			sync.consider(current, m)
		}
		m.Full = true
		sync.downloaded = append(sync.downloaded, m.ID)
		added = append(added, m)
	}
	if err := s.commitMail(email, added, nil, nil, sync); err != nil {
		return errors.New(diskError)
	}
	sync.changed = len(added) > 0
	return nil
}

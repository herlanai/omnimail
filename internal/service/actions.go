package service

import (
	"context"
	"net/mail"
	"regexp"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type ActionInput struct {
	Email  string `json:"email"`
	Folder string `json:"folder"`
	ID     string `json:"id"`
	Action string `json:"action"`
}

const (
	staleMessage    = "这封邮件已变更或不属于当前邮箱，请刷新列表后重试"
	invalidAction   = "当前文件夹不支持此操作"
	actionCanceled  = "操作已取消，请刷新后重试"
	actionSaveError = "邮箱操作已完成，但本地记录保存失败，请勿重复提交"
)

// Feo-style local views. Newsletter senders alone are not a signal for ads,
// and manual choices override the classifier for this one message only.
var offerSubject = regexp.MustCompile(`(?i)限时(?:优惠|折扣|促销)|优惠券|专属优惠|大促|折扣码|优惠码|买一送一|满减|\b(?:flash sale|on sale|special offer|exclusive offer|promo code|coupon|black friday|cyber monday|shop now|[0-9]{1,2}%\s*off)\b`)
var digestSubject = regexp.MustCompile(`(?i)\b(?:newsletter|weekly digest|daily digest)\b|每周简报|每日简报|订阅周刊`)

func (d store) inboxCategory(email string, m mailbox.Message) string {
	if override := d.Categories[email][m.ID]; d.sourceFolder(email, override) == "inbox" {
		return override
	}
	// A known Gmail result, including the primary inbox, takes precedence
	// over local heuristics. Keep the latter for mail without a result.
	switch m.GmailCategory {
	case "inbox", "promotions", "social", "updates":
		if d.gmailCategories(email) {
			return m.GmailCategory
		}
	}
	subject := strings.ToLower(strings.TrimSpace(m.Subject))
	for _, prefix := range []string{"re:", "fw:", "fwd:", "回复:", "回复：", "转发:", "转发："} {
		if strings.HasPrefix(subject, prefix) {
			return "inbox"
		}
	}
	if offerSubject.MatchString(subject) {
		return "promotions"
	}
	if digestSubject.MatchString(subject) {
		return "subscriptions"
	}
	if from, err := mail.ParseAddress(m.From); err == nil {
		local, domain, _ := strings.Cut(strings.ToLower(from.Address), "@")
		if local == "newsletter" || strings.HasPrefix(local, "newsletter+") || strings.HasPrefix(local, "newsletter-") {
			return "subscriptions"
		}
		for _, provider := range []string{"substack.com", "beehiiv.com", "buttondown.email", "buttondown.com"} {
			if domain == provider || strings.HasSuffix(domain, "."+provider) {
				return "subscriptions"
			}
		}
	}
	return "inbox"
}

func physicalFolder(view string) string {
	switch view {
	case "promotions", "subscriptions", "social", "updates":
		return "inbox"
	case "inbox", "starred", "sent", "drafts", "junk", "trash":
		return view
	default:
		return ""
	}
}

func (d store) inView(email, view string, m mailbox.Message) bool {
	switch view {
	case "starred":
		// IMAP Starred is a separate view with folder-scoped UIDs.
		if server, ok := d.Servers[email]; ok && protocol(server) == "imap" {
			return m.Folder == "starred" && m.Starred
		}
		return m.Starred && m.Folder != "trash" && m.Folder != "junk"
	case "sent", "drafts", "junk", "trash":
		return m.Folder == view
	default:
		return m.Folder == "inbox" && d.inboxCategory(email, m) == view
	}
}

func (d store) localIndex(email, view, id string) int {
	index := -1
	for i, m := range d.Messages[email] {
		if id != "" && m.ID == id && d.inView(email, view, m) {
			if index >= 0 {
				return -1
			}
			index = i
		}
	}
	return index
}

func (d *store) classify(email, id, category string) {
	if d.Categories == nil {
		d.Categories = make(map[string]map[string]string)
	}
	if d.Categories[email] == nil {
		d.Categories[email] = make(map[string]string)
	}
	d.Categories[email][id] = category
}

func (s *Service) Action(ctx context.Context, r ActionInput) Status {
	return s.actionWith(ctx, r, mailbox.Action)
}

// Queue read/unread in arrival order, including a manual unread immediately
// after opening mail. Other messages never wait for this IMAP session.
func (s *Service) queueReadFlag(ctx context.Context, account string, messages ...string) func() {
	done := make(chan struct{})
	// Reserve the whole selection before waiting. Overlapping batches cannot
	// wait on each other, and a later manual unread stays behind the batch.
	var pending []chan struct{}
	s.mu.Lock()
	for _, message := range messages {
		key := [2]string{account, message}
		if previous, ok := s.readFlags.Swap(key, done); ok && previous != done {
			pending = append(pending, previous.(chan struct{}))
		}
	}
	s.mu.Unlock()
	release := func() {
		close(done)
		for _, message := range messages {
			s.readFlags.CompareAndDelete([2]string{account, message}, done)
		}
	}
	for i, prev := range pending {
		select {
		case <-prev:
		case <-ctx.Done():
			// Cancellation must not let the next waiter overtake an earlier write.
			go func() {
				for _, ch := range pending[i:] {
					<-ch
				}
				release()
			}()
			return nil
		}
	}
	return release
}

func (s *Service) actionWith(ctx context.Context, r ActionInput, apply func(context.Context, mailbox.Account, string, string, string) error) Status {
	return s.actionFrom(ctx, s.read(), r, apply)
}

// Keep the original account generation when an operation spans a reader launch.
func (s *Service) actionFrom(ctx context.Context, d store, r ActionInput, apply func(context.Context, mailbox.Account, string, string, string) error) Status {
	if ctx.Err() != nil {
		return Status{actionCanceled}
	}
	if r.ID == "" || len(r.ID) > 256 {
		return Status{staleMessage}
	}
	a, ok := d.account(r.Email)
	if !ok {
		return Status{missingAccount}
	}
	local := d.localMail(a)
	remoteRead := !local && (r.Action == "read" || r.Action == "unread")
	if remoteRead {
		release := s.queueReadFlag(ctx, d.secretID(a.Email), r.ID)
		if release == nil {
			return Status{actionCanceled}
		}
		defer release()
	} else {
		s.write.Lock()
		defer s.write.Unlock()
	}
	now := s.read()
	if !sameAccount(d, now, a.Email) {
		return Status{missingAccount}
	}
	if ctx.Err() != nil {
		return Status{actionCanceled}
	}
	d = now
	source := d.sourceFolder(a.Email, r.Folder)
	if source == "" {
		return Status{staleMessage}
	}
	localCategory := false
	switch r.Action {
	case "promotions", "subscriptions":
		if source != "inbox" {
			return Status{invalidAction}
		}
		localCategory = true
	case "inbox":
		if source != "inbox" && source != "trash" && source != "junk" {
			return Status{invalidAction}
		}
		localCategory = source == "inbox"
	case "junk", "trash":
		if r.Action == source {
			return Status{invalidAction}
		}
	case "pin", "unpin":
		if d.localIndex(a.Email, r.Folder, r.ID) < 0 {
			return Status{staleMessage}
		}
		if err := s.update(func(next *store) {
			if r.Action == "unpin" {
				delete(next.Pins[a.Email], r.ID)
				return
			}
			if next.Pins == nil {
				next.Pins = make(map[string]map[string]bool)
			}
			if next.Pins[a.Email] == nil {
				next.Pins[a.Email] = make(map[string]bool)
			}
			next.Pins[a.Email][r.ID] = true
		}); err != nil {
			return Status{diskError}
		}
		return Status{}
	case "read", "unread", "star", "unstar":
	default:
		return Status{invalidAction}
	}

	index := d.localIndex(a.Email, r.Folder, r.ID)
	// The same IMAP UID can move between Gmail tabs after a refresh.
	// Revalidate the view before a stale selection reaches the server.
	if index < 0 && (local || strings.HasPrefix(r.Folder, "custom-") || source == "inbox" && d.gmailCategories(a.Email)) {
		return Status{staleMessage}
	}
	moving := !localCategory && (r.Action == "junk" || r.Action == "trash" || r.Action == "inbox")
	destinationID := r.ID
	if !local {
		if selected := d.Categories[a.Email][r.ID]; source == "inbox" && selected != "" && selected != r.Folder {
			return Status{staleMessage}
		}
		server, err := s.credentials(ctx, d, a.Email)
		if err != nil {
			return Status{err.Error()}
		}
		switch {
		case moving:
			destinationID, err = mailbox.Move(ctx, server, source, r.ID, r.Action)
		case localCategory:
			err = apply(ctx, server, source, r.ID, "check")
		default:
			err = apply(ctx, server, source, r.ID, r.Action)
		}
		if err != nil {
			return Status{err.Error()}
		}
	}
	if remoteRead {
		// Merge the confirmed flag into the latest row, preserving concurrent
		// stars, body fills and moves. changeMail advances the revision so an
		// older in-flight list cannot replace the acknowledged flag.
		s.write.Lock()
		defer s.write.Unlock()
		now := s.read()
		if !sameAccount(d, now, a.Email) {
			return Status{missingAccount}
		}
		d = now
		// A local reclassification can change the view, but not the IMAP UID.
		index = slices.IndexFunc(d.Messages[a.Email], func(m mailbox.Message) bool {
			return m.ID == r.ID && m.Folder == source
		})
	}
	var change func(*store)
	var put []mailbox.Message
	var remove []string
	if localCategory {
		change = func(next *store) { next.classify(a.Email, r.ID, r.Action) }
	} else if moving {
		change = func(next *store) {
			delete(next.Categories[a.Email], r.ID)
			delete(next.Pins[a.Email], r.ID)
			if r.Action == "inbox" && destinationID != "" {
				next.classify(a.Email, destinationID, "inbox")
			}
			for i, chat := range next.Chats {
				if chat.Email == a.Email && chat.MessageID == r.ID {
					next.Chats[i].MessageID = ""
					next.Chats[i].Saved = false
				}
			}
		}
		if !local {
			remove = []string{r.ID}
		}
	}
	if !localCategory && index >= 0 {
		m := d.Messages[a.Email][index]
		m.Full = false
		switch r.Action {
		case "read", "unread":
			m.Unread = r.Action == "unread"
		case "star", "unstar":
			m.Starred = r.Action == "star"
		case "junk", "trash", "inbox":
			if !local && destinationID != "" && d.Messages[a.Email][index].Full {
				if cached, e := s.cachedMessage(d, a.Email, r.ID); e == nil {
					m = cached
				}
			}
			m.ID, m.Folder = destinationID, r.Action
		}
		if m.ID != "" {
			put = []mailbox.Message{m}
		}
	}
	if err := s.changeMail(a.Email, put, remove, change); err != nil {
		if !local && !localCategory {
			return Status{actionSaveError}
		}
		return Status{diskError}
	}
	return Status{}
}

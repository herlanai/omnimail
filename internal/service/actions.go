package service

import (
	"context"
	"net/mail"
	"regexp"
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
	staleMessage  = "这封邮件已变更或不属于当前邮箱，请刷新列表后重试"
	invalidAction = "当前文件夹不支持此操作"
)

// Feo-style local views. Newsletter senders alone are not a signal for ads,
// and manual choices override the classifier for this one message only.
var offerSubject = regexp.MustCompile(`(?i)限时(?:优惠|折扣|促销)|优惠券|专属优惠|大促|折扣码|优惠码|买一送一|满减|\b(?:flash sale|on sale|special offer|exclusive offer|promo code|coupon|black friday|cyber monday|shop now|[0-9]{1,2}%\s*off)\b`)
var digestSubject = regexp.MustCompile(`(?i)\b(?:newsletter|weekly digest|daily digest)\b|每周简报|每日简报|订阅周刊`)

func (d store) inboxCategory(email string, m mailbox.Message) string {
	switch override := d.Categories[email][m.ID]; override {
	case "inbox", "promotions", "subscriptions":
		return override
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
	case "promotions", "subscriptions":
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
		return m.Starred && m.Folder != "trash" && m.Folder != "junk"
	case "inbox", "promotions", "subscriptions":
		return m.Folder == "inbox" && d.inboxCategory(email, m) == view
	default:
		return m.Folder == view && physicalFolder(view) != ""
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
	s.write.Lock()
	defer s.write.Unlock()
	if ctx.Err() != nil {
		return Status{"操作已取消，请刷新后重试"}
	}
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return Status{missingAccount}
	}
	source := physicalFolder(r.Folder)
	if r.ID == "" || len(r.ID) > 256 || source == "" {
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
	case "read", "unread", "star", "unstar":
	default:
		return Status{invalidAction}
	}

	index := -1
	destinationID := ""
	moving := !localCategory && (r.Action == "junk" || r.Action == "trash" || r.Action == "inbox")
	if a.Local {
		index = d.localIndex(a.Email, r.Folder, r.ID)
		if index < 0 {
			return Status{staleMessage}
		}
	} else {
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
			// Only verify ownership and UID for a local category assignment.
			err = mailbox.Action(ctx, server, source, r.ID, "check")
		default:
			err = mailbox.Action(ctx, server, source, r.ID, r.Action)
		}
		if err != nil {
			return Status{err.Error()}
		}
		if !localCategory && !moving {
			return Status{}
		}
	}
	err := s.update(func(next *store) {
		if localCategory {
			next.classify(a.Email, r.ID, r.Action)
			return
		}
		if moving {
			// A physical move invalidates an IMAP UID. Never transfer a
			// category by matching a subject or a sender to another letter.
			delete(next.Categories[a.Email], r.ID)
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
		if !a.Local {
			return
		}
		m := &next.Messages[a.Email][index]
		switch r.Action {
		case "read", "unread":
			m.Unread = r.Action == "unread"
		case "star", "unstar":
			m.Starred = r.Action == "star"
		case "junk", "trash", "inbox":
			m.Folder = r.Action
			if r.Action == "inbox" {
				next.classify(a.Email, r.ID, "inbox")
			}
		}
	})
	if err != nil {
		if !a.Local && moving {
			return Status{"邮箱操作已完成，但本地记录保存失败，请勿重复提交"}
		}
		return Status{diskError}
	}
	return Status{}
}

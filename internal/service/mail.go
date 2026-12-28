package service

import (
	"context"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
)

type MailQuery struct {
	Email  string `json:"email"`
	Folder string `json:"folder"`
	ID     string `json:"id,omitempty"`
}
type MailResult struct {
	Download string            `json:"download,omitempty"`
	Messages []mailbox.Message `json:"messages"`
	Error    string            `json:"error"`
}

func (s *Service) List(ctx context.Context, r MailQuery) MailResult {
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return MailResult{Error: missingAccount}
	}
	source := physicalFolder(r.Folder)
	if source == "" {
		return MailResult{Error: invalidAction}
	}
	items := d.Messages[a.Email]
	if !a.Local {
		server, err := s.credentials(ctx, d, a.Email)
		if err != nil {
			return MailResult{Error: err.Error()}
		}
		limit := 50
		if source == "inbox" {
			limit = 100
		}
		items, err = mailbox.List(ctx, server, source, limit)
		if err != nil {
			return MailResult{Error: err.Error()}
		}
	}
	var out MailResult
	for _, m := range items {
		if !d.inView(a.Email, r.Folder, m) {
			continue
		}
		if source == "inbox" {
			m.Folder = r.Folder
		}
		m.Body, m.Markdown, m.HTML, m.Attachments = "", "", "", nil
		out.Messages = append(out.Messages, m)
		if !a.Local && len(out.Messages) == 50 {
			break
		}
	}
	return out
}

func (s *Service) Read(ctx context.Context, r MailQuery) MailResult {
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return MailResult{Error: missingAccount}
	}
	source := physicalFolder(r.Folder)
	if source == "" || r.ID == "" {
		return MailResult{Error: staleMessage}
	}
	if !a.Local {
		server, err := s.credentials(ctx, d, a.Email)
		if err != nil {
			return MailResult{Error: err.Error()}
		}
		m, err := mailbox.Read(ctx, server, source, r.ID)
		if err != nil {
			return MailResult{Error: err.Error()}
		}
		if !d.inView(a.Email, r.Folder, m) {
			return MailResult{Error: staleMessage}
		}
		if source == "inbox" {
			m.Folder = r.Folder
		}
		return s.details(m)
	}
	// Local reads update the unread flag. Recheck membership under the
	// writer lock so a stale read cannot undo a concurrent move.
	s.write.Lock()
	defer s.write.Unlock()
	d = s.read()
	i := d.localIndex(a.Email, r.Folder, r.ID)
	if i < 0 {
		return MailResult{Error: staleMessage}
	}
	m := d.Messages[a.Email][i]
	if m.Unread {
		if err := s.update(func(next *store) { next.Messages[a.Email][i].Unread = false }); err != nil {
			return MailResult{Error: diskError}
		}
		m.Unread = false
	}
	if source == "inbox" {
		m.Folder = r.Folder
	}
	return s.details(m)
}

type ChatInput struct {
	Email string `json:"email"`
	Text  string `json:"text"`
	ID    string `json:"id,omitempty"`
}

type SaveInput struct {
	Draft     compose.Draft `json:"draft"`
	ID        string        `json:"id,omitempty"`
	MessageID string        `json:"messageId,omitempty"`
}
type Result struct {
	Chat  *Chat  `json:"chat,omitempty"`
	Error string `json:"error"`
}
type ChatID struct {
	ID string `json:"id"`
}

func (d store) chat(key string) (Chat, bool) {
	for _, c := range d.Chats {
		if c.ID == key {
			return c, true
		}
	}
	return Chat{}, false
}

func (s *Service) OpenChat(_ context.Context, r ChatID) Result {
	c, ok := s.read().chat(r.ID)
	if !ok {
		return Result{Error: "找不到这段对话"}
	}
	return Result{Chat: &c}
}
func (s *Service) DeleteChat(_ context.Context, r ChatID) Status {
	s.write.Lock()
	defer s.write.Unlock()
	if err := s.update(func(d *store) {
		d.Chats = slices.DeleteFunc(d.Chats, func(c Chat) bool { return c.ID == r.ID })
	}); err != nil {
		return Status{diskError}
	}
	return Status{}
}

func (s *Service) Chat(ctx context.Context, r ChatInput) Result {
	s.write.Lock()
	defer s.write.Unlock()
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return Result{Error: missingAccount}
	}
	if strings.TrimSpace(r.Text) == "" {
		return Result{Error: "请先输入写信要求"}
	}
	c := Chat{ID: id(), Email: a.Email, Title: shorten(r.Text, 28)}
	if r.ID != "" {
		c, ok = d.chat(r.ID)
		if !ok {
			return Result{Error: "找不到这段对话，请重新开始"}
		}
		if c.Saved && compose.StartsLetter(r.Text) {
			c = Chat{ID: id(), Email: a.Email, Title: shorten(r.Text, 28)}
		}
	}
	req := compose.Request{Text: r.Text, Selected: a.Email}
	if c.Draft != nil {
		current := *c.Draft
		if c.Email != a.Email {
			current.From = a.Email
		}
		req.Current = &current
	}
	for _, account := range d.Accounts {
		if !a.Local && account.Local {
			continue
		}
		req.Accounts = append(req.Accounts, compose.Address{Email: account.Email, Name: account.Name})
	}
	req.Contacts = d.contacts(a)
	req.AddressBook = func(email string) []compose.Address {
		sender, _ := d.account(email)
		return d.contacts(sender)
	}
	cfg, err := s.model(d.Model)
	if err != nil {
		return Result{Error: err.Error()}
	}
	res, err := compose.Compose(ctx, req, cfg)
	if err != nil {
		return Result{Error: err.Error()}
	}
	turn := Turn{User: r.Text, Reply: res.Reply}
	if res.Draft != nil {
		if sender, found := d.account(res.Draft.From); found {
			if !sender.Local && a.Local && slices.ContainsFunc(demoContacts, func(p compose.Address) bool { return p.Email == res.Draft.To }) && !strings.Contains(r.Text, res.Draft.To) {
				res.Ready = false
				res.Draft.To = ""
				turn.Reply = "这看起来是示例地址。要存入真实邮箱，请提供收件人的实际邮箱地址。"
				if res.English {
					turn.Reply = "Please enter the actual recipient’s email before saving to a connected mailbox."
				}
			}
			if sender.Email != c.Email {
				c.MessageID = ""
			}
			c.Email = sender.Email
		}
		c.Saved = c.Saved && c.Draft != nil && *c.Draft == *res.Draft
		c.Draft = res.Draft
		if c.Draft.Subject != "" {
			c.Title = shorten(c.Draft.Subject, 48)
		}
	}
	if res.Ready {
		turn.Reply = "写好了，已保存到草稿箱。"
		if res.English {
			turn.Reply = "Your email is ready in Drafts."
		}
		if c.MessageID != "" {
			turn.Reply = "已按你的要求更新草稿。"
			if res.English {
				turn.Reply = "I’ve updated your draft."
			}
		}
	}
	c.Turns = append(slices.Clone(c.Turns), turn)
	if len(c.Turns) > 60 {
		c.Turns = c.Turns[len(c.Turns)-60:]
	}
	return s.commit(ctx, d, c, res.Ready)
}

func (s *Service) Save(ctx context.Context, r SaveInput) Result {
	s.write.Lock()
	defer s.write.Unlock()
	d := s.read()
	a, ok := d.account(r.Draft.From)
	if !ok {
		return Result{Error: missingAccount}
	}
	c := Chat{ID: id(), Email: a.Email, MessageID: r.MessageID}
	if r.ID != "" {
		c, ok = d.chat(r.ID)
		if !ok || c.Email != a.Email || c.MessageID != r.MessageID {
			return Result{Error: "草稿已变更，请重新打开"}
		}
	} else if r.MessageID != "" {
		for _, other := range d.Chats {
			if other.Email == a.Email && other.MessageID == r.MessageID {
				c = other
				break
			}
		}
	}
	c.Draft = &r.Draft
	c.Title = shorten(r.Draft.Subject, 48)
	return s.commit(ctx, d, c, true)
}

func shorten(text string, n int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > n {
		return string(runes[:n]) + "…"
	}
	return string(runes)
}

func (s *Service) saveDraft(ctx context.Context, d store, c Chat) (mailbox.Message, error) {
	v := c.Draft
	a, ok := d.account(c.Email)
	if !ok || v == nil || v.From != a.Email {
		return mailbox.Message{}, errors.New(missingAccount)
	}
	if to, err := mail.ParseAddressList(v.To); err != nil || len(to) == 0 || len(v.To) > 8192 || strings.ContainsAny(v.To, "\r\n") {
		return mailbox.Message{}, errors.New("请填写有效的收件人地址")
	}
	if strings.TrimSpace(v.Subject) == "" || strings.ContainsAny(v.Subject, "\r\n\x00") || len(v.Subject) > 1000 || strings.TrimSpace(v.Body) == "" || strings.ContainsRune(v.Body, 0) || len(v.Body) > 100000 {
		return mailbox.Message{}, errors.New("请检查主题与正文内容或长度")
	}
	m := mailbox.Message{ID: c.MessageID, From: v.From, To: v.To, Subject: v.Subject, Body: v.Body, Preview: shorten(v.Body, 120), Date: time.Now(), Folder: "drafts"}
	if !a.Local {
		server, err := s.credentials(ctx, d, a.Email)
		if err != nil {
			return m, err
		}
		return mailbox.SaveDraft(ctx, server, m)
	}
	if m.ID == "" {
		m.ID = id()
	} else if !slices.ContainsFunc(d.Messages[a.Email], func(prev mailbox.Message) bool { return prev.ID == m.ID && prev.Folder == "drafts" }) {
		return m, errors.New("原草稿不存在，请刷新草稿箱")
	}
	return m, nil
}

func (s *Service) commit(ctx context.Context, d store, c Chat, save bool) Result {
	a, _ := d.account(c.Email)
	var m mailbox.Message
	if save {
		var err error
		m, err = s.saveDraft(ctx, d, c)
		if err != nil {
			return Result{Error: err.Error()}
		}
		c.MessageID = m.ID
		c.Saved = true
		c.Warning = m.Warning
	}
	err := s.update(func(d *store) {
		if save && a.Local {
			items := slices.DeleteFunc(d.Messages[a.Email], func(item mailbox.Message) bool { return item.ID == m.ID })
			d.Messages[a.Email] = append([]mailbox.Message{m}, items...)
		}
		d.Chats = slices.DeleteFunc(d.Chats, func(prev Chat) bool { return prev.ID == c.ID })
		d.Chats = append([]Chat{c}, d.Chats...)
		d.Prefs.Email = c.Email
	})
	if err != nil {
		if save && !a.Local {
			return Result{Error: "草稿已写入远程邮箱，但本地记录保存失败。请刷新草稿箱，避免重复保存"}
		}
		return Result{Error: diskError}
	}
	return Result{Chat: &c}
}

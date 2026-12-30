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
	"github.com/herlanai/omnimail/internal/mailcache"
)

type MailQuery struct {
	Email     string `json:"email"`
	Folder    string `json:"folder"`
	ID        string `json:"id,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Cached    bool   `json:"cached,omitempty"`
	Peek      bool   `json:"peek,omitempty"`
	BodyFirst bool   `json:"bodyFirst,omitempty"`
	Reload    bool   `json:"reload,omitempty"` // mail.read only: refresh the cached rendering without changing flags.
}
type MailResult struct {
	Download string            `json:"download,omitempty"`
	Messages []mailbox.Message `json:"messages"`
	Warning  string            `json:"warning,omitempty"`
	More     bool              `json:"more,omitempty"`
	Error    string            `json:"error"`
}

func (s *Service) List(ctx context.Context, r MailQuery) MailResult {
	return s.listWith(ctx, r, nil, nil)
}

func (s *Service) list(ctx context.Context, r MailQuery, fetch popFetcher) MailResult {
	return s.listWith(ctx, r, fetch, nil)
}

func (s *Service) listWith(ctx context.Context, r MailQuery, fetch popFetcher, imap imapLister) MailResult {
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return MailResult{Error: missingAccount}
	}
	source := d.sourceFolder(a.Email, r.Folder)
	if source == "" || r.Offset < 0 {
		return MailResult{Error: invalidAction}
	}
	if d.cacheFailed[a.Email] {
		return MailResult{Error: cacheError}
	}
	var out MailResult
	if !a.Local && !r.Cached && r.Offset == 0 {
		var err error
		gmailTab := r.Folder == "promotions" || r.Folder == "social" || r.Folder == "updates"
		if !d.localMail(a) || r.Folder == "inbox" || gmailTab && d.gmailCategories(a.Email) {
			var result *inboxSync
			result, err = s.syncFolder(ctx, d, a.Email, source, fetch, imap)
			if result != nil {
				out.Warning = result.categoryWarning
			}
		}
		current := s.read()
		if !sameAccount(d, current, a.Email) {
			return MailResult{Error: missingAccount}
		}
		d = current
		// Folder management and background sync run independently.
		if d.sourceFolder(a.Email, r.Folder) != source {
			return MailResult{Error: invalidAction}
		}
		if err != nil {
			if len(d.Messages[a.Email]) == 0 || err.Error() == appPasswordRequired || err.Error() == diskError {
				return MailResult{Error: err.Error()}
			}
			out.Warning = imapOffline
			if d.localMail(a) {
				out.Warning = popOffline
			}
		}
	}
	// Partition before applying the offset so a pin on a later page appears
	// on page one, preserving mailbox order inside each group.
	pins := d.Pins[a.Email]
	for _, pinned := range []bool{true, false} {
		if pinned && len(pins) == 0 {
			continue
		}
		for _, m := range d.Messages[a.Email] {
			if pins[m.ID] != pinned || !d.inView(a.Email, r.Folder, m) {
				continue
			}
			if r.Offset > 0 {
				r.Offset--
				continue
			}
			if !a.Local && len(out.Messages) == 50 {
				out.More = true
				return out
			}
			if source == "inbox" {
				m.Folder = r.Folder
			}
			m.Pinned = pinned
			out.Messages = append(out.Messages, listSummary(m))
		}
	}
	return out
}

func (s *Service) Read(ctx context.Context, r MailQuery) MailResult {
	if r.Reload {
		return s.readWith(ctx, r, mailbox.ReadOriginal)
	}
	return s.readWith(ctx, r, mailbox.Read)
}

func (s *Service) readWith(ctx context.Context, r MailQuery, read imapReader) MailResult {
	d := s.read()
	a, ok := d.account(r.Email)
	if !ok {
		return MailResult{Error: missingAccount}
	}
	var m mailbox.Message
	var err error
	if r.Reload {
		r.Peek = true
		m, err = s.reloadRichBody(ctx, d, a, r, read)
	} else {
		m, err = s.message(ctx, d, a, r, read)
	}
	if err != nil {
		return MailResult{Error: err.Error()}
	}
	if !r.Peek && m.Unread && d.localMail(a) {
		s.write.Lock()
		defer s.write.Unlock()
		now := s.read()
		i := now.localIndex(a.Email, r.Folder, r.ID)
		if !sameAccount(d, now, a.Email) || i < 0 {
			return MailResult{Error: staleMessage}
		}
		row := now.Messages[a.Email][i]
		row.Unread, row.Full = false, false
		if err := s.changeMail(a.Email, []mailbox.Message{row}, nil, nil); err != nil {
			return MailResult{Error: diskError}
		}
		m.Unread = false
	}
	if d.sourceFolder(a.Email, r.Folder) == "inbox" {
		m.Folder = r.Folder
	}
	d.resolveSummaryFolders(a.Email, m.AISummary)
	// A cold IMAP read has already stored the complete MIME message. Match
	// GetBody on subsequent opens without sending large files over the bridge.
	if r.BodyFirst {
		bytes := 0
		for _, file := range m.Attachments {
			bytes += len(strings.TrimRight(file.Data, "=")) * 3 / 4
		}
		if bytes > mailcache.InlineFileLimit {
			m.Attachments, m.AttachmentsDeferred = nil, true
		}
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
	Chat       *Chat  `json:"chat,omitempty"`
	ReviewSend bool   `json:"reviewSend,omitempty"` // Transient UI intent, never confirmation or chat history.
	Error      string `json:"error"`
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
	sendOnly := compose.SendOnly(r.Text)
	c := Chat{ID: id(), Email: a.Email, Title: shorten(r.Text, 28)}
	if r.ID != "" {
		c, ok = d.chat(r.ID)
		if !ok {
			return Result{Error: "找不到这段对话，请重新开始"}
		}
		if sendOnly && c.Email != a.Email {
			return Result{Error: "草稿已变更，请重新打开"}
		}
		if c.Saved && !sendOnly && compose.StartsLetter(r.Text) {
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
	for _, account := range d.visibleAccounts() {
		req.Accounts = append(req.Accounts, compose.Address{Email: account.Email, Name: account.Name})
	}
	req.Contacts = d.contacts(a)
	req.AddressBook = func(email string) []compose.Address {
		sender, _ := d.account(email)
		return d.contacts(sender)
	}
	var cfg compose.Config
	// Reviewing a saved draft requires neither a model call nor its key.
	if !sendOnly {
		var err error
		cfg, err = s.model(d.Model)
		if err != nil {
			return Result{Error: err.Error()}
		}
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
	// An editor save, move or previous send invalidates the chat snapshot.
	// A request to send cannot resurrect it or implicitly switch accounts.
	review := res.ReviewSend && (res.Ready || c.Saved)
	if review {
		turn.Reply = "请在编辑器中核对收件人和正文，确认后才会发送。"
		if res.English {
			turn.Reply = "Review the recipient and message in the editor. Sending requires your confirmation."
		}
	}
	c.Turns = append(slices.Clone(c.Turns), turn)
	if len(c.Turns) > 60 {
		c.Turns = c.Turns[len(c.Turns)-60:]
	}
	if ctx.Err() != nil {
		return Result{Error: "操作已取消，请刷新后重试"}
	}
	out := s.commit(ctx, d, c, res.Ready)
	out.ReviewSend = review && out.Chat != nil && out.Chat.Saved
	return out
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
	if !d.localMail(a) {
		server, err := s.credentials(ctx, d, a.Email)
		if err != nil {
			return m, err
		}
		return mailbox.SaveDraft(ctx, server, m)
	}
	if m.ID == "" {
		m.ID = id()
	} else if i := d.localIndex(a.Email, "drafts", m.ID); i < 0 {
		return m, errors.New("原草稿不存在，请刷新草稿箱")
	} else {
		m.Starred = d.Messages[a.Email][i].Starred
	}
	return m, nil
}

func (s *Service) commit(ctx context.Context, d store, c Chat, save bool) Result {
	a, _ := d.account(c.Email)
	local := d.localMail(a)
	var m mailbox.Message
	oldID := c.MessageID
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
	var put []mailbox.Message
	var remove []string
	if save {
		m.Full = true
		put = []mailbox.Message{m}
		if oldID != "" && oldID != m.ID && m.Warning == "" {
			remove = []string{oldID}
		}
	}
	err := s.changeMail(a.Email, put, remove, func(d *store) {
		d.Chats = slices.DeleteFunc(d.Chats, func(prev Chat) bool { return prev.ID == c.ID })
		d.Chats = append([]Chat{c}, d.Chats...)
		d.Prefs.Email = c.Email
	})
	if err != nil {
		if save && !local {
			return Result{Error: "草稿已写入远程邮箱，但本地记录保存失败。请刷新草稿箱，避免重复保存"}
		}
		return Result{Error: diskError}
	}
	return Result{Chat: &c}
}

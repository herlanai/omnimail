package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

type Letter struct {
	ID          string               `json:"id,omitempty"`
	From        string               `json:"from"`
	To          string               `json:"to"`
	Cc          string               `json:"cc,omitempty"`
	Bcc         string               `json:"bcc,omitempty"`
	Subject     string               `json:"subject"`
	Body        string               `json:"body"`
	Markdown    string               `json:"markdown,omitempty"`
	HTML        string               `json:"html,omitempty"`
	Attachments []mailbox.Attachment `json:"attachments,omitempty"`
}
type WriteInput struct {
	Letter            *Letter `json:"letter,omitempty"`
	Upload            string  `json:"upload,omitempty"`
	Confirm           bool    `json:"confirm,omitempty"`
	PreserveSelection bool    `json:"-"` // A CLI draft must not switch the account in the desktop window.
}
type Receipt struct {
	ID      string `json:"id"`
	Warning string `json:"warning"`
	Error   string `json:"error"`
}

func (r Receipt) Uncertain() bool {
	return r.Error == mailbox.SendUnconfirmed || r.Error == mailbox.DraftUnconfirmed
}

func (s *Service) Compose(ctx context.Context, r WriteInput) Receipt {
	return s.writeLetter(ctx, r, false)
}

func (s *Service) Send(ctx context.Context, r WriteInput) Receipt {
	return runSend(ctx, r.Confirm, func(ctx context.Context) Receipt {
		return s.writeLetter(ctx, r, true)
	})
}

func (s *Service) uploaded(ctx context.Context, key string) *Letter {
	t := &s.transfers
	t.Lock()
	defer t.Unlock()
	f := t.items[key]
	if ctx.Err() != nil || f == nil || f.download || time.Now().After(f.expires) {
		return nil
	}
	delete(t.items, key)
	var l Letter
	if json.Unmarshal(f.body.Bytes(), &l) != nil {
		return nil
	}
	return &l
}

// Validate checks the local constraints without consulting the keychain or mail server.
func (l *Letter) Validate(send bool) error {
	if err := mailbox.ValidateInlineImages(l.HTML); err != nil {
		return err
	}
	if strings.ContainsAny(l.Subject+l.To+l.Cc+l.Bcc, "\r\n\x00") || len(l.Subject) > 1000 || len(l.Body) > 256<<10 || len(l.Markdown) > 2<<20 || len(l.HTML) > 2<<20 || len(l.To)+len(l.Cc)+len(l.Bcc) > 16384 {
		return errors.New("请检查邮件内容或长度")
	}
	if send && l.To == "" {
		return errors.New("请填写收件人邮箱地址")
	}
	if strings.TrimSpace(l.Subject) == "" && strings.TrimSpace(l.Body) == "" && len(l.Attachments) == 0 {
		return errors.New("请先填写主题或正文")
	}
	if send && strings.TrimSpace(l.Subject) == "" {
		return errors.New("请填写邮件主题")
	}
	for _, s := range []string{l.To, l.Cc, l.Bcc} {
		if s == "" {
			continue
		}
		if list, err := mail.ParseAddressList(s); err != nil || len(list) == 0 {
			return errors.New("请检查收件人、抄送和密送的邮箱地址")
		}
	}
	sum := 0
	for _, a := range l.Attachments {
		data, err := base64.StdEncoding.DecodeString(a.Data)
		sum += len(data)
		if err != nil || sum > 5<<20 || len(l.Attachments) > 20 || strings.TrimSpace(a.Name) == "" || len(a.Name) > 512 || strings.ContainsAny(a.Name, "/\\\r\n\x00") {
			return errors.New("附件名称或数据无效，或附件合计超过 5 MB")
		}
	}
	return nil
}
func (s *Service) writeLetter(ctx context.Context, r WriteInput, send bool) Receipt {
	return s.writeLetterWith(ctx, r, send, mailbox.Send)
}

type smtpSubmit func(context.Context, mailbox.Account, mailbox.Message) (mailbox.Message, error)

func (s *Service) writeLetterWith(ctx context.Context, r WriteInput, send bool, submit smtpSubmit) Receipt {
	return s.writeWith(ctx, r, send, submit, mailbox.DeleteDraft)
}

func (s *Service) writeWith(ctx context.Context, r WriteInput, send bool, submit smtpSubmit, cleanup func(context.Context, mailbox.Account, string) error) Receipt {
	l := r.Letter
	if r.Upload != "" {
		l = s.uploaded(ctx, r.Upload)
	} else if l != nil {
		snapshot := *l
		snapshot.Attachments = slices.Clone(l.Attachments)
		l = &snapshot
	}
	if send && ctx.Err() != nil {
		return Receipt{Error: sendCanceled}
	}
	if l == nil {
		return Receipt{Error: transferError}
	}
	l.Subject = strings.TrimSpace(l.Subject)
	if err := l.Validate(send); err != nil {
		return Receipt{Error: err.Error()}
	}
	var edited atomic.Bool
	if send {
		key := submissionKey(l)
		if _, taken := s.sending.LoadOrStore(key, &edited); taken {
			return Receipt{Error: sendingAlready}
		}
		defer s.sending.Delete(key)
	} else {
		s.write.Lock()
		defer s.write.Unlock()
	}
	d := s.read()
	if send && ctx.Err() != nil {
		return Receipt{Error: sendCanceled}
	}
	a, ok := d.account(l.From)
	if !ok || a.Email != l.From {
		return Receipt{Error: missingAccount}
	}
	m := mailbox.Message{ID: l.ID, From: a.Email, FromName: a.Name, To: l.To, Cc: l.Cc, Bcc: l.Bcc, Subject: l.Subject, Body: l.Body, Markdown: l.Markdown, HTML: l.HTML, Attachments: l.Attachments, Date: time.Now(), Folder: "drafts", Preview: shorten(l.Body, 120)}
	local := d.localMail(a)
	if (local || send) && l.ID != "" {
		i := d.localIndex(a.Email, "drafts", l.ID)
		if i < 0 {
			return Receipt{Error: "原草稿不存在，请刷新草稿箱"}
		}
		m.Starred = !send && d.Messages[a.Email][i].Starred
	}
	// POP3 stores drafts locally, but only a demo account can simulate sending.
	if a.Local || local && !send {
		if send || l.ID == "" {
			m.ID = id()
		}
		if send {
			m.Folder = "sent"
		}
	} else {
		server, err := s.credentials(ctx, d, a.Email)
		if err != nil {
			return Receipt{Error: err.Error()}
		}
		if send {
			if server.SMTPHost == "" {
				return Receipt{Error: "请先在邮箱设置中配置 SMTP 服务器"}
			}
			if !sameAccount(d, s.read(), a.Email) {
				return Receipt{Error: missingAccount}
			}
			m, err = submit(ctx, server, m)
			if err == nil && !local && l.ID != "" {
				now := s.read()
				if sameAccount(d, now, a.Email) && now.localIndex(a.Email, "drafts", l.ID) >= 0 {
					if e := cleanup(ctx, server, l.ID); e != nil {
						m.Warning += e.Error()
					}
				}
			}
		} else {
			m, err = mailbox.SaveDraft(ctx, server, m)
		}
		if err != nil {
			return Receipt{Error: err.Error()}
		}
	}
	// SMTP, the Sent copy and remote cleanup all run outside the writer.
	// Only reconcile the confirmed submission with the current mailbox now.
	if send {
		s.write.Lock()
		defer s.write.Unlock()
		now := s.read()
		if !sameAccount(d, now, a.Email) {
			return Receipt{ID: m.ID, Warning: sentAccountChanged}
		}
		if l.ID != "" && (edited.Load() || now.localIndex(a.Email, "drafts", l.ID) < 0) {
			l.ID = "" // A newer or moved draft is independent of this receipt.
		}
	}
	var remove []string
	if l.ID != "" && l.ID != m.ID && (local || m.Warning == "") {
		remove = []string{l.ID}
	}
	m.Full = true
	err := s.changeMail(a.Email, []mailbox.Message{m}, remove, func(d *store) {
		if l.ID != "" && l.ID != m.ID && d.Pins[a.Email][l.ID] {
			delete(d.Pins[a.Email], l.ID)
			if !send && m.ID != "" {
				d.Pins[a.Email][m.ID] = true
			}
		}
		if !send && !r.PreserveSelection {
			d.Prefs.Email = a.Email
		}
		// The old conversational draft is now a snapshot. Future turns must
		// create a separate draft and never overwrite the hand-edited version.
		if l.ID != "" {
			for i, c := range d.Chats {
				if c.Email == a.Email && c.MessageID == l.ID {
					d.Chats[i].MessageID = ""
					d.Chats[i].Saved = false
				}
			}
		}
	})
	if err != nil {
		if a.Local || local && !send {
			return Receipt{Error: diskError}
		}
		m.Warning += "邮箱操作已完成，但本地记录保存失败，请勿重复提交"
	}
	return Receipt{ID: m.ID, Warning: m.Warning}
}

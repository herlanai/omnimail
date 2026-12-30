// Package mailbox reads IMAP folders and POP3 messages, saves drafts and submits explicitly sent mail.
package mailbox

import (
	"context"
	"crypto/x509"
	"errors"
	"mime"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

type Account struct {
	Email            string         `json:"email"`
	Protocol         string         `json:"protocol,omitempty"`
	IncomingStartTLS bool           `json:"incomingStartTLS,omitempty"`
	Host             string         `json:"host"`
	Port             int            `json:"port"`
	Username         string         `json:"username,omitempty"`
	DraftsFolder     string         `json:"draftsFolder,omitempty"`
	Password         string         `json:"-"`
	SMTPHost         string         `json:"smtpHost,omitempty"`
	SMTPPort         int            `json:"smtpPort,omitempty"`
	SMTPUsername     string         `json:"smtpUsername,omitempty"`
	StartTLS         bool           `json:"startTLS,omitempty"`
	SMTPPassword     string         `json:"-"`
	roots            *x509.CertPool // nil uses the system trust store
}

type Attachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// AISummary is local reader state, separate from the email and its list preview.
type AISummary struct {
	Text  string        `json:"text"`
	Count int           `json:"count"`
	Links []SummaryLink `json:"links"`
}

type SummaryLink struct {
	Phrase string         `json:"phrase"`
	Quote  string         `json:"quote"`
	Source *SummaryTarget `json:"source,omitempty"` // Nil points into the current message.
}

type SummaryTarget struct {
	ID       string    `json:"id"`
	Folder   string    `json:"folder"`
	HeaderID string    `json:"headerId"`
	Date     time.Time `json:"date"`
	From     string    `json:"from"`
}

// Links use unique phrases, in reading order. Recompute positions locally
// instead of persisting byte offsets that differ between Go and JavaScript.
func (s AISummary) Valid() bool {
	if len(s.Text) > 95_000 || strings.TrimSpace(s.Text) == "" || strings.ContainsRune(s.Text, 0) ||
		s.Count < 1 || s.Count > 8 || len(s.Links) > 12 {
		return false
	}
	end := 0
	for _, link := range s.Links {
		at := strings.Index(s.Text, link.Phrase)
		if at < end || at != strings.LastIndex(s.Text, link.Phrase) || strings.TrimSpace(link.Phrase) == "" ||
			len(link.Phrase) > 256 || strings.TrimSpace(link.Quote) == "" || len(link.Quote) > 1536 {
			return false
		}
		if src := link.Source; src != nil && (src.ID == "" || src.Folder == "" || src.HeaderID == "" ||
			len(src.ID) > 256 || len(src.Folder) > 256 || len(src.HeaderID) > 256 || len(src.From) > 2048) {
			return false
		}
		end = at + len(link.Phrase)
	}
	return true
}

type Message struct {
	ID                  string       `json:"id"`
	HeaderID            string       `json:"headerId,omitempty"`  // Digest of Message-ID, never a mailbox locator.
	ParentIDs           []string     `json:"parentIds,omitempty"` // Ancestor digests, direct parent last.
	GmailCategory       string       `json:"gmailCategory,omitempty"`
	GmailUID            uint32       `json:"gmailUid,omitempty"` // Read-only correspondence for cached POP copies.
	GmailValidity       uint32       `json:"gmailValidity,omitempty"`
	Folder              string       `json:"folder"`
	From                string       `json:"from"`
	FromName            string       `json:"fromName"`
	To                  string       `json:"to"`
	Cc                  string       `json:"cc,omitempty"`
	Bcc                 string       `json:"bcc,omitempty"`
	Subject             string       `json:"subject"`
	Body                string       `json:"body"`
	AISummary           *AISummary   `json:"aiSummary,omitempty"`
	RichBody            string       `json:"richBody,omitempty"` // Sanitized read-only HTML.
	Full                bool         `json:"-"`                  // Complete body available for local caching.
	HTML                string       `json:"html,omitempty"`
	Markdown            string       `json:"markdown,omitempty"`
	Attachments         []Attachment `json:"attachments,omitempty"`
	AttachmentsDeferred bool         `json:"attachmentsDeferred,omitempty"` // Display-only. Never written to the index.
	Preview             string       `json:"preview"`
	Date                time.Time    `json:"date"`
	Unread              bool         `json:"unread"`
	Starred             bool         `json:"starred"`
	Pinned              bool         `json:"pinned,omitempty"` // Local list metadata, never sent to the server.
	Warning             string       `json:"warning,omitempty"`
}

var (
	errUnavailable = errors.New("无法连接 IMAP 服务器，请检查主机、TLS 端口和网络")
	errFolder      = errors.New("无法打开此文件夹，请检查网页版邮箱的 IMAP 访问设置")
	errDrafts      = errors.New("找不到草稿箱，请检查邮箱的草稿箱文件夹名称")
	errStale       = errors.New("这封邮件已变更或不属于当前邮箱，请刷新列表后重试")
)

type session struct {
	*imapclient.Client
	account Account
	stop    func()
}

func (s *session) close() {
	s.stop()
	s.Client.Close()
}

func connect(ctx context.Context, account Account) (*session, error) {
	return connectIMAP(ctx, account, 45*time.Second, nil)
}

func connectIMAP(ctx context.Context, account Account, limit time.Duration, updates *imapclient.UnilateralDataHandler) (*session, error) {
	if account.Protocol == "pop3" {
		return nil, errProtocol
	}
	if err := account.prepareIncoming(); err != nil {
		return nil, err
	}
	conn, closeConn, err := account.dialIncoming(ctx, limit)
	if err != nil {
		return nil, errUnavailable
	}
	options := &imapclient.Options{
		WordDecoder:           &mime.WordDecoder{CharsetReader: charset.Reader},
		TLSConfig:             account.tlsConfig(account.Host),
		UnilateralDataHandler: updates,
	}
	var c *imapclient.Client
	if account.IncomingStartTLS {
		c, err = imapclient.NewStartTLS(conn, options)
		if err != nil {
			closeConn()
			return nil, errUnavailable
		}
	} else {
		c = imapclient.New(conn, options)
	}
	s := &session{c, account, closeConn}
	if c.WaitGreeting() != nil {
		s.close()
		return nil, errUnavailable
	}
	if c.Login(account.Username, account.Password).Wait() != nil {
		s.close()
		return nil, errors.New("IMAP 登录失败，请确认已开启 IMAP 并使用客户端授权码")
	}
	// As in Feo, identify the client before SELECT for providers such as 163.
	if c.Caps().Has(imap.CapID) {
		if _, err := c.ID(&imap.IDData{Name: "OmniMail", Version: "0.2.1", Vendor: "OmniMail"}).Wait(); err != nil {
			s.close()
			return nil, errors.New("邮箱服务器拒绝了客户端身份（IMAP ID），请检查客户端访问设置")
		}
	}
	return s, nil
}

// Verify checks access without writing test messages or creating folders.
func Verify(ctx context.Context, a Account) error {
	if a.Protocol == "pop3" {
		p, err := connectPOP(ctx, a)
		if err != nil {
			return err
		}
		defer p.close()
		p.quit()
		return nil
	}
	s, err := connect(ctx, a)
	if err != nil {
		return err
	}
	defer s.close()
	if _, err = s.open("inbox", true); err != nil {
		return err
	}
	_, err = s.open("drafts", true)
	return err
}

type folderRole struct {
	attr  imap.MailboxAttr
	names []string
}

var roles = map[string]folderRole{
	"drafts":  {imap.MailboxAttrDrafts, []string{"drafts", "draft", "draft messages", "草稿箱", "草稿", "草稿匣"}},
	"sent":    {imap.MailboxAttrSent, []string{"sent", "sent items", "sent mail", "sent messages", "已发送", "已发送邮件", "已傳送", "寄件备份", "寄件備份", "已寄出郵件"}},
	"trash":   {imap.MailboxAttrTrash, []string{"trash", "deleted", "deleted items", "deleted messages", "bin", "已删除", "已删除邮件", "已刪除", "废纸篓", "垃圾桶"}},
	"junk":    {imap.MailboxAttrJunk, []string{"spam", "junk", "junk e-mail", "junk email", "垃圾邮件", "垃圾郵件", "垃圾箱"}},
	"starred": {imap.MailboxAttrFlagged, []string{"starred", "flagged", "星标邮件", "已加星号", "星號郵件"}},
}

func detectFolder(folders []*imap.ListData, role folderRole) string {
	fallback := ""
	for _, f := range folders {
		selectable, special := true, false
		for _, attr := range f.Attrs {
			if strings.EqualFold(string(attr), string(imap.MailboxAttrNoSelect)) || strings.EqualFold(string(attr), string(imap.MailboxAttrNonExistent)) {
				selectable = false
			}
			if strings.EqualFold(string(attr), string(role.attr)) {
				special = true
			}
		}
		if !selectable {
			continue
		}
		if special {
			return f.Mailbox
		}
		name := f.Mailbox
		if i := strings.LastIndex(name, string(f.Delim)); f.Delim != 0 && i >= 0 {
			name = name[i+len(string(f.Delim)):]
		}
		for _, candidate := range role.names {
			if strings.EqualFold(name, candidate) && (fallback == "" || name == f.Mailbox) {
				fallback = f.Mailbox
			}
		}
	}
	return fallback
}

type folder struct {
	key, name string
	*imap.SelectData
}

func (s *session) folderName(key string) (string, error) {
	name := "INBOX"
	if key == "drafts" && s.account.DraftsFolder != "" {
		name = s.account.DraftsFolder
	} else if key != "inbox" {
		role, ok := roles[key]
		if !ok {
			return "", errFolder
		}
		specialUse := s.Caps().Has(imap.CapSpecialUse)
		list, err := s.List("", "*", &imap.ListOptions{ReturnSpecialUse: specialUse}).Collect()
		if err != nil && specialUse {
			list, err = s.List("", "*", nil).Collect()
		}
		if err != nil {
			return "", errFolder
		}
		name = detectFolder(list, role)
		if name == "" {
			switch key {
			case "starred":
				name = "INBOX" // Filter with UID SEARCH FLAGGED in List.
			case "drafts":
				return "", errDrafts
			default:
				return "", errFolder
			}
		}
	}
	return name, nil
}
func (s *session) open(key string, readOnly bool) (folder, error) {
	name, err := s.folderName(key)
	if err != nil {
		return folder{}, err
	}
	data, err := s.Select(name, &imap.SelectOptions{ReadOnly: readOnly}).Wait()
	if err != nil {
		return folder{}, errFolder
	}
	return folder{key, name, data}, nil
}

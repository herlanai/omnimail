// Package mailbox reads IMAP folders, saves drafts and submits explicitly sent mail.
package mailbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"mime"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
)

type Account struct {
	Email        string         `json:"email"`
	Host         string         `json:"host"`
	Port         int            `json:"port"`
	Username     string         `json:"username,omitempty"`
	DraftsFolder string         `json:"draftsFolder,omitempty"`
	Password     string         `json:"-"`
	SMTPHost     string         `json:"smtpHost,omitempty"`
	SMTPPort     int            `json:"smtpPort,omitempty"`
	SMTPUsername string         `json:"smtpUsername,omitempty"`
	StartTLS     bool           `json:"startTLS,omitempty"`
	OAuthToken   string         `json:"-"`
	SMTPPassword string         `json:"-"`
	roots        *x509.CertPool // nil uses the system trust store
}

type Attachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

type Message struct {
	ID          string       `json:"id"`
	Folder      string       `json:"folder"`
	From        string       `json:"from"`
	FromName    string       `json:"fromName"`
	To          string       `json:"to"`
	Cc          string       `json:"cc,omitempty"`
	Bcc         string       `json:"bcc,omitempty"`
	Subject     string       `json:"subject"`
	Body        string       `json:"body"`
	HTML        string       `json:"html,omitempty"`
	Markdown    string       `json:"markdown,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Preview     string       `json:"preview"`
	Date        time.Time    `json:"date"`
	Unread      bool         `json:"unread"`
	Starred     bool         `json:"starred"`
	Warning     string       `json:"warning,omitempty"`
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
	addr, err := mail.ParseAddress(account.Email)
	if err != nil || addr.Address != account.Email || (account.Password == "" && account.OAuthToken == "") {
		return nil, errors.New("请填写有效的邮箱地址和客户端授权码")
	}
	if account.OAuthToken != "" && !strings.EqualFold(account.Host, "imap.gmail.com") {
		return nil, errGoogle
	}
	if account.Username == "" {
		account.Username = account.Email
	}
	if account.Port == 0 {
		account.Port = 993
	}
	if account.Port < 1 || account.Port > 65535 || account.Host == "" ||
		strings.ContainsAny(account.Host, " /@\t\r\n") || strings.ContainsAny(account.DraftsFolder, "\r\n\x00") {
		return nil, errUnavailable
	}

	// IMAP commands can outlive DialContext. Tear down the connection on
	// cancellation too, including while waiting for the greeting or APPEND.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	dialer := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 12 * time.Second},
		Config:    &tls.Config{ServerName: account.Host, MinVersion: tls.VersionTLS12, RootCAs: account.roots},
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(account.Host, strconv.Itoa(account.Port)))
	if err != nil {
		cancel()
		return nil, errUnavailable
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	c := imapclient.New(conn, &imapclient.Options{WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}})
	s := &session{c, account, func() { stop(); cancel() }}
	if c.WaitGreeting() != nil {
		s.close()
		return nil, errUnavailable
	}
	if account.OAuthToken != "" {
		if c.Authenticate(googleAuth{account.Email, account.OAuthToken}) != nil {
			s.close()
			return nil, errGoogle
		}
	} else if c.Login(account.Username, account.Password).Wait() != nil {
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

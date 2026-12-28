package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"net"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

var (
	errGoogle   = errors.New("Google 邮箱授权无效，请重新连接 Google 账号")
	errSMTP     = errors.New("无法建立安全的 SMTP 连接，请检查服务器、端口和 TLS 设置")
	errSMTPAuth = errors.New("SMTP 验证失败，请检查发件账号、授权码及 SMTP 服务是否开启")
)

// Gmail uses the same SASL mechanism for IMAP and SMTP. Never fall back to
// password auth or send a bearer token to a user-configured third-party host.
type googleAuth struct{ email, token string }

func (g googleAuth) Start() (string, []byte, error) {
	if g.token == "" || strings.ContainsAny(g.email+g.token, "\x00\x01\r\n") {
		return "", nil, errGoogle
	}
	return "XOAUTH2", []byte("user=" + g.email + "\x01auth=Bearer " + g.token + "\x01\x01"), nil
}

// Gmail expects a final empty response to an OAuth error challenge.
func (googleAuth) Next([]byte) ([]byte, error) { return []byte{}, nil }

func connectSMTP(ctx context.Context, a Account) (*smtp.Client, func(), error) {
	identity, err := mail.ParseAddress(a.Email)
	if err != nil || identity.Address != a.Email {
		return nil, nil, errSMTPAuth
	}
	if a.OAuthToken != "" && !strings.EqualFold(a.SMTPHost, "smtp.gmail.com") {
		return nil, nil, errGoogle
	}
	if a.SMTPPort == 0 {
		a.SMTPPort = 465
		if a.StartTLS {
			a.SMTPPort = 587
		}
	}
	if a.SMTPHost == "" || strings.ContainsAny(a.SMTPHost, " /@\t\r\n") || a.SMTPPort < 1 || a.SMTPPort > 65535 {
		return nil, nil, errSMTP
	}
	if a.SMTPUsername == "" {
		a.SMTPUsername = a.Email
	}
	if a.SMTPPassword == "" {
		a.SMTPPassword = a.Password
	}
	if a.OAuthToken == "" && a.SMTPPassword == "" {
		return nil, nil, errSMTPAuth
	}

	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	addr := net.JoinHostPort(a.SMTPHost, strconv.Itoa(a.SMTPPort))
	d := net.Dialer{Timeout: 12 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		cancel()
		return nil, nil, errSMTP
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	closeConn := func() { stop(); cancel(); conn.Close() }
	config := &tls.Config{ServerName: a.SMTPHost, MinVersion: tls.VersionTLS12, RootCAs: a.roots}
	var c *smtp.Client
	if a.StartTLS || a.SMTPPort == 587 {
		c, err = smtp.NewClientStartTLS(conn, config)
		if err != nil {
			closeConn()
			return nil, nil, errSMTP
		}
	} else {
		c = smtp.NewClient(tls.Client(conn, config))
	}
	c.CommandTimeout = 25 * time.Second
	c.SubmissionTimeout = 45 * time.Second
	ok, methods := c.Extension("AUTH")
	state, tlsOK := c.TLSConnectionState()
	if !tlsOK || !state.HandshakeComplete {
		closeConn()
		return nil, nil, errSMTP
	}
	if !ok {
		closeConn()
		return nil, nil, errSMTPAuth
	}
	advertised := strings.Fields(strings.ToUpper(methods))
	var auth sasl.Client
	switch {
	case a.OAuthToken != "":
		auth = googleAuth{a.Email, a.OAuthToken}
	case slices.Contains(advertised, "PLAIN"):
		auth = sasl.NewPlainClient("", a.SMTPUsername, a.SMTPPassword)
	case slices.Contains(advertised, "LOGIN"):
		auth = sasl.NewLoginClient(a.SMTPUsername, a.SMTPPassword)
	default:
		closeConn()
		return nil, nil, errSMTPAuth
	}
	if err = c.Auth(auth); err != nil {
		closeConn()
		if a.OAuthToken != "" {
			return nil, nil, errGoogle
		}
		return nil, nil, errSMTPAuth
	}
	return c, closeConn, nil
}

// VerifySMTP authenticates without starting a mail transaction.
func VerifySMTP(ctx context.Context, a Account) error {
	_, closeConn, err := connectSMTP(ctx, a)
	if err == nil {
		closeConn()
	}
	return err
}

// Send submits one explicit message. Never silently retry an uncertain DATA
// result, nor convert a failed sent-folder copy into a failed submission.
func Send(ctx context.Context, a Account, m Message) (Message, error) {
	if m.From != "" && !strings.EqualFold(m.From, a.Email) {
		return Message{}, errors.New("发件邮箱与当前账号不一致")
	}
	m.From, m.Folder, m.Unread, m.Starred, m.Warning = a.Email, "sent", false, false, ""
	m.Date = time.Now().Truncate(time.Second)
	_, domain, _ := strings.Cut(a.Email, "@")
	id := draftPrefix + rand.Text() + "@" + domain
	raw, recipients, err := encodeMessage(m, id, true)
	if err != nil {
		return Message{}, err
	}
	c, closeConn, err := connectSMTP(ctx, a)
	if err != nil {
		return Message{}, err
	}
	// SendMail submits DATA only if every RCPT succeeds.
	err = c.SendMail(a.Email, recipients, bytes.NewReader(raw))
	closeConn()
	if err != nil {
		var reply *smtp.SMTPError
		if errors.As(err, &reply) {
			return Message{}, errors.New("SMTP 服务器拒绝提交，请检查收件地址和邮箱发送限制")
		}
		return Message{}, errors.New("发送结果未确认，请先在原邮箱核实，避免重复发送")
	}
	m.Preview, m.ID = preview(m.Body), "sent-"+id
	if !strings.EqualFold(a.SMTPHost, "smtp.gmail.com") {
		if savedID, err := saveSent(ctx, a, m, id, raw); err != nil {
			m.Warning = "SMTP 服务器已接受邮件，未能确认已发送副本。请勿重复发送"
		} else if savedID != "" {
			m.ID = savedID
		}
	}
	return m, nil
}

func saveSent(ctx context.Context, a Account, m Message, messageID string, raw []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	s, err := connect(ctx, a)
	if err != nil {
		return "", err
	}
	defer s.close()
	f, err := s.open("sent", false)
	if err != nil {
		return "", err
	}
	uid, err := s.findMessage(messageID)
	if err != nil {
		return "", err
	}
	if uid == 0 {
		if m.Bcc != "" {
			raw, _, err = encodeMessage(m, messageID, false)
			if err != nil {
				return "", err
			}
		}
		uid, err = s.appendMessage(f, raw, messageID, []imap.Flag{imap.FlagSeen})
		if err != nil || uid == 0 {
			return "", err
		}
	}
	return s.id(f, uid, messageID), nil
}

package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

const SendUnconfirmed = "发送结果未确认，请先在原邮箱核实，避免重复发送"

var (
	errSMTP     = errors.New("无法建立安全的 SMTP 连接，请检查服务器、端口和 TLS 设置")
	errSMTPAuth = errors.New("SMTP 验证失败，请检查发件账号、授权码及 SMTP 服务是否开启")
)

func connectSMTP(ctx context.Context, a Account) (*smtp.Client, func(), error) {
	if err := a.prepareSMTP(); err != nil {
		return nil, nil, err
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
	config := a.tlsConfig(a.SMTPHost)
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
		return Message{}, errors.New(SendUnconfirmed)
	}
	m.Preview, m.ID = preview(m.Body), "sent-"+id
	if a.Protocol != "pop3" && !strings.EqualFold(a.SMTPHost, "smtp.gmail.com") {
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

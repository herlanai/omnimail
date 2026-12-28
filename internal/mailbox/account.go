package mailbox

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	errProtocol = errors.New("请选择 IMAP 或 POP3 收信协议")
	errIdentity = errors.New("请填写有效的邮箱地址和客户端授权码")
	errIncoming = errors.New("请检查收信服务器地址和端口")
	errOutgoing = errors.New("请检查 SMTP 服务器地址和端口")
)

// ValidateAccount performs the same local checks as a connection attempt.
// Saving an account never needs DNS, network access or a trial login.
func ValidateAccount(a Account) error {
	if err := a.prepareIncoming(); err != nil {
		return err
	}
	if a.SMTPHost != "" {
		return a.prepareSMTP()
	}
	return nil
}

func validEndpoint(host string, port int) bool {
	if host == "" || len(host) > 253 || port < 1 || port > 65535 {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for label := range strings.SplitSeq(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validLogin(email, user, password string) bool {
	if len(email) > 254 || len(user) > 505 || len(password) > 4096 ||
		strings.TrimSpace(user) == "" || strings.TrimSpace(password) == "" ||
		strings.IndexFunc(user, unicode.IsControl) >= 0 || strings.IndexFunc(password, unicode.IsControl) >= 0 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}

func (a *Account) prepareIncoming() error {
	port, upgradePort := 993, 143
	switch a.Protocol {
	case "", "imap":
	case "pop3":
		port, upgradePort = 995, 110
	default:
		return errProtocol
	}
	if a.Port == 0 {
		a.Port = port
		if a.IncomingStartTLS {
			a.Port = upgradePort
		}
	}
	if !validEndpoint(a.Host, a.Port) || len(a.DraftsFolder) > 1024 || strings.IndexFunc(a.DraftsFolder, unicode.IsControl) >= 0 {
		return errIncoming
	}
	if a.Username == "" {
		a.Username = a.Email
	}
	// POP3 command lines including the verb, space and CRLF fit in 512 bytes.
	if !validLogin(a.Email, a.Username, a.Password) || a.Protocol == "pop3" && len(a.Password) > 505 {
		return errIdentity
	}
	return nil
}

func (a *Account) prepareSMTP() error {
	if a.SMTPPort == 0 {
		a.SMTPPort = 465
		if a.StartTLS {
			a.SMTPPort = 587
		}
	}
	if !validEndpoint(a.SMTPHost, a.SMTPPort) {
		return errOutgoing
	}
	if a.SMTPUsername == "" {
		a.SMTPUsername = a.Email
	}
	if a.SMTPPassword == "" {
		a.SMTPPassword = a.Password
	}
	if !validLogin(a.Email, a.SMTPUsername, a.SMTPPassword) {
		return errSMTPAuth
	}
	return nil
}

func (a Account) tlsConfig(host string) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: a.roots}
}

// dialIncoming bounds the full session, including blocking library commands
// after DialContext. The protocol must upgrade STARTTLS before authentication.
func (a Account) dialIncoming(ctx context.Context, limit time.Duration) (net.Conn, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	d := net.Dialer{Timeout: 12 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", net.JoinHostPort(a.Host, strconv.Itoa(a.Port)))
	if err != nil {
		cancel()
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	closeConn := func() { stop(); cancel(); raw.Close() }
	if a.IncomingStartTLS {
		return raw, closeConn, nil
	}
	secure := tls.Client(raw, a.tlsConfig(a.Host))
	if err := secure.HandshakeContext(ctx); err != nil {
		closeConn()
		return nil, nil, err
	}
	return secure, closeConn, nil
}

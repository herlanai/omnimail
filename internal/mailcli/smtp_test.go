//go:build darwin || linux

package mailcli_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcli"
	"github.com/herlanai/omnimail/internal/service"
	"github.com/zalando/go-keyring"
)

var smtpRoots sync.Once

type submission struct {
	from string
	to   []string
	data []byte
}

type smtpSession struct {
	conn  net.Conn
	auth  bool
	msg   submission
	inbox chan submission
}

func (s *smtpSession) Reset()                 { s.msg = submission{} }
func (*smtpSession) Logout() error            { return nil }
func (*smtpSession) AuthMechanisms() []string { return []string{"PLAIN"} }
func (s *smtpSession) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, password string) error {
		if user != "fixture" || password != "fixture-smtp" {
			return smtp.ErrAuthFailed
		}
		s.auth = true
		return nil
	}), nil
}
func (s *smtpSession) Mail(from string, _ *smtp.MailOptions) error {
	if !s.auth {
		return smtp.ErrAuthRequired
	}
	s.msg.from = from
	return nil
}
func (s *smtpSession) Rcpt(to string, _ *smtp.RcptOptions) error {
	if to == "reject@example.org" {
		return &smtp.SMTPError{Code: 550, Message: "private diagnostic"}
	}
	s.msg.to = append(s.msg.to, to)
	return nil
}
func (s *smtpSession) Data(r io.Reader) error {
	raw, err := io.ReadAll(r)
	if err == nil {
		s.msg.data = raw
		s.inbox <- s.msg
		if slices.Contains(s.msg.to, "drop@example.org") {
			// Lose the acknowledgement after accepting the entire message.
			s.conn.Close()
		}
	}
	return err
}

func TestRunLoopbackSMTP(t *testing.T) {
	// Trust httptest's fixed loopback certificate only in this test binary.
	cert := httptest.NewTLSServer(nil)
	config := &tls.Config{Certificates: cert.TLS.Certificates, MinVersion: tls.VersionTLS12}
	t.Setenv("GODEBUG", "x509usefallbackroots=1")
	smtpRoots.Do(func() {
		roots := x509.NewCertPool()
		roots.AddCert(cert.Certificate())
		x509.SetFallbackRoots(roots)
	})
	cert.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", config)
	if err != nil {
		t.Fatal(err)
	}
	var sessions atomic.Int32
	inbox := make(chan submission, 4)
	server := smtp.NewServer(smtp.BackendFunc(func(c *smtp.Conn) (smtp.Session, error) {
		sessions.Add(1)
		return &smtpSession{conn: c.Conn(), inbox: inbox}, nil
	}))
	server.Domain = "smtp.example.org"
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	t.Cleanup(func() {
		server.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})

	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := service.New(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	account := mailbox.Account{
		Email: "sender@example.org", Protocol: "pop3", Host: "127.0.0.1", Port: 995,
		SMTPHost: "127.0.0.1", SMTPPort: ln.Addr().(*net.TCPAddr).Port, SMTPUsername: "fixture",
	}
	if result := s.Connect(ctx, service.ConnectInput{Server: account, Password: "fixture-pop", SMTPPassword: "fixture-smtp", SkipTest: true}); result.Error != "" {
		t.Fatal(result.Error)
	}
	accounts := mailcli.Execute(ctx, s, mailcli.Request{Command: "accounts"}).Accounts
	if len(accounts) != 1 || accounts[0].Email != account.Email || accounts[0].Demo || !accounts[0].CanSend {
		t.Fatal("expected only the configured SMTP account")
	}
	const input = `{"from":"sender@example.org","to":"to@example.org","cc":"copy@example.org","bcc":"hidden@example.org","subject":"Trial","body":"Test message"}`
	run := func(raw, status string, code int, flags ...string) mailcli.Result {
		t.Helper()
		var out bytes.Buffer
		got := mailcli.Run(ctx, dir, append([]string{"send", "--json"}, flags...), strings.NewReader(raw), &out)
		var r mailcli.Result
		if json.Unmarshal(out.Bytes(), &r) != nil || got != code || r.Status != status || r.OK != (code == 0) ||
			(r.ID != "") != (status == "submitted") || (r.Error != "") != (code != 0) || r.Demo || r.Warning != "" {
			t.Fatalf("expected %d %s, got %d %s", code, status, got, out.String())
		}
		for _, private := range []string{"private diagnostic", "hidden@example.org", "fixture-smtp", "Test message"} {
			if strings.Contains(out.String(), private) {
				t.Fatal("CLI exposed private fields")
			}
		}
		return r
	}
	run(strings.Replace(input, account.Email, "studio@example.com", 1), "account_not_found", 1, "--confirm")
	run(input, "confirmation_required", 2)
	run(input, "validated", 0, "--dry-run")
	if sessions.Load() != 0 {
		t.Fatal("validation contacted SMTP")
	}
	run(strings.Replace(input, "hidden@", "reject@", 1), "failed", 1, "--confirm")
	if sessions.Load() != 1 || len(inbox) != 0 {
		t.Fatal("partial submission after rejected recipient")
	}
	sent := run(input, "submitted", 0, "--confirm")
	if sent.From != account.Email || sessions.Load() != 2 || len(inbox) != 1 {
		t.Fatal("expected one accepted submission")
	}
	wire := <-inbox
	if wire.from != account.Email || !slices.Equal(wire.to, []string{"to@example.org", "copy@example.org", "hidden@example.org"}) {
		t.Fatal("incorrect envelope")
	}
	m, err := mail.ReadMessage(bytes.NewReader(wire.data))
	if err != nil {
		t.Fatal(err)
	}
	if _, hasBCC := m.Header["Bcc"]; hasBCC || m.Header.Get("Subject") != "Trial" ||
		bytes.Contains(wire.data, []byte("hidden@example.org")) || !bytes.Contains(wire.data, []byte("Test message")) {
		t.Fatal("unexpected SMTP message")
	}
	run(strings.Replace(input, "hidden@", "drop@", 1), "unknown", 3, "--confirm")
	if sessions.Load() != 3 || len(inbox) != 1 {
		t.Fatal("unexpected submission count after a lost SMTP acknowledgement")
	}
	reopened, err := service.New(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	result := reopened.List(ctx, service.MailQuery{Email: account.Email, Folder: "sent", Cached: true})
	if result.Error != "" || len(result.Messages) != 1 || result.Messages[0].ID != sent.ID {
		t.Fatal("CLI receipt does not match local Sent copy")
	}
}

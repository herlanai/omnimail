package mailbox

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

type submission struct {
	from string
	to   []string
	body []byte
}

type smtpFixture struct {
	authenticated bool
	envelope      submission
	inbox         chan submission
}

func (*smtpFixture) Reset()                   {}
func (*smtpFixture) Logout() error            { return nil }
func (*smtpFixture) AuthMechanisms() []string { return []string{"PLAIN"} }
func (s *smtpFixture) Auth(mech string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, password string) error {
		if user != "test-smtp" || password != "test-smtp-password" {
			return smtp.ErrAuthFailed
		}
		s.authenticated = true
		return nil
	}), nil
}
func (s *smtpFixture) Mail(from string, _ *smtp.MailOptions) error {
	if !s.authenticated {
		return smtp.ErrAuthRequired
	}
	s.envelope = submission{from: from}
	return nil
}
func (s *smtpFixture) Rcpt(to string, _ *smtp.RcptOptions) error {
	if to == "reject@example.org" {
		return &smtp.SMTPError{Code: 550, Message: "sensitive server response"}
	}
	s.envelope.to = append(s.envelope.to, to)
	return nil
}
func (s *smtpFixture) Data(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err == nil {
		s.envelope.body = data
		s.inbox <- s.envelope
	}
	return err
}

func testSMTP(t *testing.T, a Account, startTLS bool) (Account, <-chan submission) {
	t.Helper()
	certs := httptest.NewTLSServer(nil)
	config := &tls.Config{Certificates: certs.TLS.Certificates, MinVersion: tls.VersionTLS12}
	a.roots.AddCert(certs.Certificate())
	certs.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if !startTLS {
		ln = tls.NewListener(ln, config)
	}
	inbox := make(chan submission, 4)
	srv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) {
		return &smtpFixture{inbox: inbox}, nil
	}))
	srv.Domain = "smtp.example.org"
	srv.TLSConfig = config
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	t.Cleanup(func() {
		srv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	a.SMTPHost = "127.0.0.1"
	a.SMTPPort = ln.Addr().(*net.TCPAddr).Port
	a.SMTPUsername = "test-smtp"
	a.SMTPPassword = "test-smtp-password"
	a.StartTLS = startTLS
	return a, inbox
}

func richMessage() Message {
	return Message{
		FromName: "小林", To: "one@example.org", Cc: "copy@example.org", Bcc: "hidden@example.org",
		Subject: "设计评审", Body: "你好！\n请查收附件。", Markdown: "**你好！**\n请查收附件。", HTML: "<p><b>你好！</b></p><p>请查收附件。</p>",
		Attachments: []Attachment{{Name: "方案与评审.pdf", Data: base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\x00\x01\xfe\xff"))}},
	}
}

func TestRichDraftSendAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name     string
		startTLS bool
	}{{"implicit TLS", false}, {"STARTTLS", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			a, _, _ := testServer(t, true)
			a, inbox := testSMTP(t, a, tc.startTLS)
			if err := VerifySMTP(ctx, a); err != nil {
				t.Fatal(err)
			}
			if len(inbox) != 0 {
				t.Fatal("verification sent mail")
			}
			m := richMessage()
			draft, err := SaveDraft(ctx, a, m)
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := Read(ctx, a, "drafts", draft.ID)
			if err != nil || reopened.Warning != "" || reopened.Body != m.Body || reopened.Markdown != m.Markdown || reopened.Cc != m.Cc || reopened.Bcc != m.Bcc || reopened.FromName != m.FromName || !slices.Equal(reopened.Attachments, m.Attachments) || reopened.HTML != "" {
				t.Fatalf("reopened=%+v, err=%v", reopened, err)
			}
			m.ID = draft.ID
			m.Subject += "（更新）"
			latest, err := SaveDraft(ctx, a, m)
			if err != nil || latest.ID == draft.ID || latest.Warning != "" {
				t.Fatalf("edit=%+v, err=%v", latest, err)
			}
			if _, err := Read(ctx, a, "drafts", draft.ID); !errors.Is(err, errStale) {
				t.Fatal("left old draft")
			}
			sent, err := Send(ctx, a, latest)
			if err != nil || sent.Warning != "" || sent.Folder != "sent" {
				t.Fatalf("sent=%+v, err=%v", sent, err)
			}
			if len(inbox) != 1 {
				t.Fatal("incorrect delivery count")
			}
			wire := <-inbox
			if wire.from != a.Email || !slices.Equal(wire.to, []string{m.To, m.Cc, m.Bcc}) {
				t.Fatalf("incorrect envelope %+v", wire)
			}
			if bytes.Contains(wire.body, []byte(m.Bcc)) || bytes.Contains(wire.body, []byte("Bcc:")) || bytes.Contains(wire.body, []byte("text/markdown")) {
				t.Fatal("Bcc or editor source leaked on SMTP wire")
			}
			r, err := mail.CreateReader(bytes.NewReader(wire.body))
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			from, _ := r.Header.AddressList("From")
			if len(from) != 1 || from[0].Name != m.FromName || from[0].Address != a.Email {
				t.Fatal("unexpected sender")
			}
			var html string
			for {
				p, err := r.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(p.Header.Get("Content-Type"), "text/html") {
					data, _ := io.ReadAll(p.Body)
					html = string(data)
				}
			}
			if html != m.HTML {
				t.Fatalf("html=%q", html)
			}
			copy, err := Read(ctx, a, "sent", sent.ID)
			if err != nil || copy.Bcc != m.Bcc || copy.Cc != m.Cc || copy.Body != m.Body || !slices.Equal(copy.Attachments, m.Attachments) || copy.HTML != "" {
				t.Fatalf("copy=%+v, err=%v", copy, err)
			}
			if _, err := Read(ctx, a, "drafts", latest.ID); err != nil {
				t.Fatal("Send deleted source")
			}
			if err := DeleteDraft(ctx, a, latest.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(ctx, a, "drafts", latest.ID); !errors.Is(err, errStale) {
				t.Fatal("draft not cleaned up")
			}
			if err := DeleteDraft(ctx, a, sent.ID); err == nil {
				t.Fatal("sent copy deleted")
			}
		})
	}
}

func TestSMTPFailureHandling(t *testing.T) {
	ctx := t.Context()
	a, _, reject := testServer(t, true)
	a, inbox := testSMTP(t, a, true)
	wrong := a
	wrong.roots = x509.NewCertPool()
	if VerifySMTP(ctx, wrong) == nil {
		t.Fatal("ignored TLS verification")
	}
	wrong = a
	wrong.SMTPPassword = "bad-password"
	if err := VerifySMTP(ctx, wrong); !errors.Is(err, errSMTPAuth) {
		t.Fatalf("auth: %v", err)
	}
	m := richMessage()
	m.Bcc = "reject@example.org"
	if _, err := Send(ctx, a, m); err == nil || strings.Contains(err.Error(), "sensitive") || len(inbox) != 0 {
		t.Fatalf("partial delivery or leaked response: %v", err)
	}
	reject()
	m.Bcc = ""
	sent, err := Send(ctx, a, m)
	if err != nil || sent.Warning == "" || len(inbox) != 1 {
		t.Fatalf("copy failure must not resubmit: %+v, %v", sent, err)
	}
}

func TestGoogleAuthAndCredentialScope(t *testing.T) {
	ctx := t.Context()
	a := Account{Email: "test@example.org", Host: "127.0.0.1", SMTPHost: "127.0.0.1", OAuthToken: "access-token", SMTPPassword: "smtp-password"}
	if err := Verify(ctx, a); !errors.Is(err, errGoogle) {
		t.Fatalf("token sent to unexpected host: %v", err)
	}
	if err := VerifySMTP(ctx, a); !errors.Is(err, errGoogle) {
		t.Fatalf("token sent to unexpected host: %v", err)
	}
	raw, _ := json.Marshal(a)
	if bytes.Contains(raw, []byte(a.OAuthToken)) || bytes.Contains(raw, []byte(a.SMTPPassword)) {
		t.Fatal("credential appeared in JSON")
	}
	auth := googleAuth{a.Email, a.OAuthToken}
	mech, initial, err := auth.Start()
	if err != nil || mech != "XOAUTH2" || string(initial) != "user=test@example.org\x01auth=Bearer access-token\x01\x01" {
		t.Fatal("invalid XOAUTH2 exchange")
	}
	response, err := auth.Next([]byte("challenge"))
	if err != nil || len(response) != 0 {
		t.Fatal("XOAUTH2 challenge must be acknowledged with empty response")
	}
	auth.token += "\r\n"
	if _, _, err := auth.Start(); err == nil {
		t.Fatal("invalid token accepted")
	}
}

func TestInvalidMessage(t *testing.T) {
	for _, m := range []Message{
		{To: "test@example.org", Cc: "bad\r\nBcc: test@example.org"},
		{To: "test@example.org", Bcc: "invalid"},
		{To: "test@example.org", Attachments: []Attachment{{Name: "../path", Data: "YQ=="}}},
		{To: "test@example.org", Attachments: []Attachment{{Name: "a", Data: "!"}}},
		{To: "test@example.org", Attachments: []Attachment{{Name: "a", Data: base64.StdEncoding.EncodeToString(make([]byte, attachmentBytes+1))}}},
		{Subject: "No recipients"},
	} {
		m.From = "sender@example.org"
		if _, _, err := encodeMessage(m, "id@example.org", true); err == nil {
			t.Fatal("invalid email accepted")
		}
	}
}

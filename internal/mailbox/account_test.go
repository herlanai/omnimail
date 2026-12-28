package mailbox

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestValidateAccount(t *testing.T) {
	base := Account{Host: "mail.example.org", Email: "test@example.org", Password: "test-secret"}
	for _, tc := range []struct {
		protocol string
		start    bool
		port     int
	}{
		{"", false, 993}, {"imap", true, 143}, {"pop3", false, 995}, {"pop3", true, 110},
	} {
		a := base
		a.Protocol, a.IncomingStartTLS = tc.protocol, tc.start
		if err := ValidateAccount(a); err != nil {
			t.Fatal("rejected incoming-only account", err)
		}
		if err := a.prepareIncoming(); err != nil || a.Port != tc.port || a.Username != a.Email {
			t.Fatal("incorrect incoming defaults")
		}
		a.SMTPHost = "::1"
		if err := a.prepareSMTP(); err != nil || a.SMTPPort != 465 || a.SMTPPassword != a.Password || a.SMTPUsername != a.Email {
			t.Fatal("incorrect SMTP defaults")
		}
		a.StartTLS, a.SMTPPort = true, 0
		if err := a.prepareSMTP(); err != nil || a.SMTPPort != 587 {
			t.Fatal("incorrect SMTP upgrade defaults")
		}
	}
	base.SMTPHost, base.SMTPPassword = "smtp.example.org", "outgoing-secret"
	raw, err := json.Marshal(base)
	if err != nil || bytes.Contains(raw, []byte("secret")) {
		t.Fatal("password exposed in account data")
	}
	for name, change := range map[string]func(*Account){
		"protocol":          func(a *Account) { a.Protocol = "smtp" },
		"email":             func(a *Account) { a.Email = "Test <test@example.org>" },
		"password":          func(a *Account) { a.Password = " " },
		"username":          func(a *Account) { a.Username = "test\r\nPASS other" },
		"POP password":      func(a *Account) { a.Protocol = "pop3"; a.Password += "\r\nQUIT" },
		"SMTP login":        func(a *Account) { a.SMTPUsername = "\x00" },
		"SMTP password":     func(a *Account) { a.SMTPPassword += "\n" },
		"folder":            func(a *Account) { a.DraftsFolder = "Drafts\n" },
		"missing host":      func(a *Account) { a.Host = "" },
		"embedded port":     func(a *Account) { a.Host += ":993" },
		"invalid host":      func(a *Account) { a.Host = "https://mail.example.org" },
		"invalid SMTP host": func(a *Account) { a.SMTPHost = "name@smtp.example.org" },
		"invalid port":      func(a *Account) { a.Port = -1 },
		"invalid SMTP port": func(a *Account) { a.SMTPPort = 65536 },
	} {
		t.Run(name, func(t *testing.T) {
			a := base
			change(&a)
			if err := ValidateAccount(a); err == nil {
				t.Fatal("accepted invalid account")
			}
		})
	}
}

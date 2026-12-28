package service

import (
	"errors"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/zalando/go-keyring"
)

func TestSavePOPAccountOffline(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	const email = "writer@demo.invalid"
	input := ConnectInput{
		Server: mailbox.Account{
			Email: email, Protocol: "pop3", Host: "pop.demo.invalid", Username: "recent:" + email,
			SMTPHost: "smtp.demo.invalid", StartTLS: true, DraftsFolder: "Ignored",
		},
		Password: "incoming-test-secret", SMTPPassword: "outgoing-test-secret", SkipTest: true,
	}
	if r := s.Connect(ctx, input); r.Error != "" {
		t.Fatal(r.Error)
	}
	checkNoSecrets(t, s, input.Password, input.SMTPPassword)
	s = openDemo(t, s.dir)
	a := s.read().Servers[email]
	if a.Protocol != "pop3" || a.Port != 995 || a.SMTPPort != 587 || a.DraftsFolder != "" || a.Username != "recent:"+email {
		t.Fatal("POP configuration did not survive a restart")
	}
	edit := ConnectInput{Server: a, Name: "Updated", Edit: true, SkipTest: true}
	if r := s.Connect(ctx, edit); r.Error != "" {
		t.Fatal(r.Error)
	}
	saved, err := s.credentials(ctx, s.read(), email)
	if err != nil || saved.Password != input.Password || saved.SMTPPassword != input.SMTPPassword {
		t.Fatal("editing the display name lost credentials")
	}
	edit.Server.Host = "bad host"
	edit.Password = "new-test-password"
	if r := s.Connect(ctx, edit); r.Error == "" || s.read().Servers[email] != a {
		t.Fatal("saving offline skipped validation")
	}
	edit.Server = mailbox.Account{Email: email, Host: "imap.demo.invalid", IncomingStartTLS: true}
	if r := s.Connect(ctx, edit); r.Error != "" {
		t.Fatal(r.Error)
	}
	imap, err := s.credentials(ctx, s.read(), email)
	if err != nil || imap.Protocol != "imap" || imap.Port != 143 || imap.SMTPPassword != "" || imap.Password != edit.Password {
		t.Fatal("failed to switch to receive-only IMAP")
	}
}

func TestLegacyGmailRequiresAppPassword(t *testing.T) {
	s, ctx := letterDemo(t), t.Context()
	const email = "writer@gmail.com"
	const key = "mail:legacy"
	server := mailbox.Account{Email: email, Host: "imap.gmail.com", Port: 993, SMTPHost: "smtp.gmail.com", SMTPPort: 465}
	if err := keyring.Set(s.vault(), key, `{"Token":{"RefreshToken":"old-test-token"}}`); err != nil {
		t.Fatal(err)
	}
	if err := s.update(func(d *store) {
		d.Accounts = append(d.Accounts, Account{Email: email, Google: true})
		d.Servers[email] = server
		d.Secrets = map[string]string{email: key}
		d.Chats = append(d.Chats, Chat{ID: "gmail-chat", Email: email, MessageID: "legacy-draft", Saved: true})
	}); err != nil {
		t.Fatal(err)
	}
	s = openDemo(t, s.dir)
	if _, err := s.credentials(ctx, s.read(), email); err == nil || err.Error() != appPasswordRequired {
		t.Fatal("unexpected credentials for legacy account")
	}
	edit := ConnectInput{Server: server, Edit: true, SkipTest: true}
	if r := s.Connect(ctx, edit); r.Error != appPasswordRequired {
		t.Fatal("legacy account accepted without new password")
	}
	edit.Password = "test-app-password"
	if r := s.Connect(ctx, edit); r.Error != "" {
		t.Fatal(r.Error)
	}
	d := s.read()
	a, ok := d.account(email)
	creds, err := s.credentials(ctx, d, email)
	if !ok || a.Google || err != nil || creds.Password != edit.Password || creds.SMTPPassword != "" {
		t.Fatal("app password migration failed")
	}
	if c := d.Chats[len(d.Chats)-1]; c.ID != "gmail-chat" || c.MessageID != "legacy-draft" || !c.Saved {
		t.Fatal("unchanged IMAP server lost draft history")
	}
	if _, err := keyring.Get(s.vault(), key); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("obsolete account token retained after migration")
	}
	checkNoSecrets(t, s, edit.Password, "old-test-token")
}

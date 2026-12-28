package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/googlemail"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/zalando/go-keyring"
)

const keyError = "无法访问系统钥匙串，请检查授权"

func (s *Service) vault() string {
	if s.desktop {
		return "com.herlanai.omnimail"
	}
	return "com.herlanai.omnimail.preview"
}

type ConnectInput struct {
	Server       mailbox.Account `json:"server"`
	Name         string          `json:"name"`
	Password     string          `json:"password"`
	SMTPPassword string          `json:"smtpPassword,omitempty"`
	Edit         bool            `json:"edit,omitempty"`
}

// A fresh key per change keeps the previous host and its credentials paired
// even if saving a new workspace fails.
type accountSecret struct {
	Password, SMTPPassword string
	Token                  *googlemail.Token
}

func (d store) secretID(email string) string {
	if name := d.Secrets[email]; name != "" {
		return name
	}
	return "imap:" + email // v0.1 IMAP-only accounts
}

func (s *Service) secret(d store, email string) (accountSecret, error) {
	raw, err := keyring.Get(s.vault(), d.secretID(email))
	if err != nil {
		return accountSecret{}, errors.New(keyError)
	}
	if d.Secrets[email] == "" {
		return accountSecret{Password: raw}, nil
	}
	var v accountSecret
	if json.Unmarshal([]byte(raw), &v) != nil {
		return accountSecret{}, errors.New(keyError)
	}
	return v, nil
}

func (s *Service) storeAccount(a mailbox.Account, name string, secret accountSecret) Status {
	name = strings.TrimSpace(name)
	if name == "" {
		name, _, _ = strings.Cut(a.Email, "@")
	}
	a.Password, a.SMTPPassword, a.OAuthToken = "", "", ""
	next := Account{Email: a.Email, Name: name, Google: secret.Token != nil}
	key := "mail:" + id()
	raw, err := json.Marshal(secret)
	if err != nil || keyring.Set(s.vault(), key, string(raw)) != nil {
		return Status{keyError}
	}
	old := ""
	if err = s.update(func(d *store) {
		if _, ok := d.Servers[a.Email]; ok {
			old = d.secretID(a.Email)
			for i, acc := range d.Accounts {
				if acc.Email == a.Email {
					d.Accounts[i] = next
				}
			}
		} else {
			d.Accounts = append(d.Accounts, next)
		}
		if d.Secrets == nil {
			d.Secrets = map[string]string{}
		}
		d.Secrets[a.Email] = key
		d.Servers[a.Email] = a
		d.Prefs.Email = a.Email
	}); err != nil {
		keyring.Delete(s.vault(), key)
		return Status{diskError}
	}
	if old != "" {
		keyring.Delete(s.vault(), old)
	}
	return Status{}
}

func (s *Service) Connect(ctx context.Context, r ConnectInput) Status {
	return s.configureAccount(ctx, r, true)
}
func (s *Service) TestAccount(ctx context.Context, r ConnectInput) Status {
	return s.configureAccount(ctx, r, false)
}

func (s *Service) configureAccount(ctx context.Context, r ConnectInput, save bool) Status {
	s.write.Lock()
	defer s.write.Unlock()
	a := r.Server
	a.Email = strings.TrimSpace(a.Email)
	a.Host = strings.TrimSpace(a.Host)
	a.SMTPHost = strings.TrimSpace(a.SMTPHost)
	a.Username = strings.TrimSpace(a.Username)
	a.SMTPUsername = strings.TrimSpace(a.SMTPUsername)
	if a.Port == 0 {
		a.Port = 993
	}
	if a.SMTPHost != "" && a.SMTPPort == 0 {
		a.SMTPPort = 465
		if a.StartTLS {
			a.SMTPPort = 587
		}
	}
	d := s.read()
	existing, ok := d.account(a.Email)
	if !r.Edit && ok {
		return Status{"该邮箱已经添加"}
	}
	if r.Edit && (!ok || existing.Local || existing.Google || existing.Email != a.Email) {
		return Status{missingAccount}
	}
	if strings.HasSuffix(strings.ToLower(a.Email), "@example.com") {
		return Status{"请填写真实邮箱地址"}
	}
	if strings.ContainsAny(r.Name, "\x00\r\n") || len(r.Name) > 240 {
		return Status{"请检查发件人名称"}
	}
	a.Password, a.SMTPPassword = r.Password, r.SMTPPassword
	if r.Edit {
		old := d.Servers[a.Email]
		sameIn := old.Host == a.Host && old.Port == a.Port && old.Username == a.Username
		sameOut := old.SMTPHost == a.SMTPHost && old.SMTPPort == a.SMTPPort && old.SMTPUsername == a.SMTPUsername && old.StartTLS == a.StartTLS
		if (!sameIn || a.SMTPHost != "" && !sameOut) && r.Password == "" {
			return Status{"修改服务器后请重新填写授权码"}
		}
		if r.Password == "" || a.SMTPHost != "" && sameOut && r.SMTPPassword == "" {
			secret, err := s.secret(d, a.Email)
			if err != nil {
				return Status{err.Error()}
			}
			if r.Password == "" {
				a.Password = secret.Password
			}
			if a.SMTPHost != "" && sameOut && r.SMTPPassword == "" {
				a.SMTPPassword = secret.SMTPPassword
			}
		}
	}
	if a.SMTPHost == "" {
		a.SMTPPassword = ""
	}
	if err := verifyMailbox(ctx, a); err != nil {
		return Status{err.Error()}
	}
	if !save {
		return Status{}
	}
	return s.storeAccount(a, r.Name, accountSecret{Password: a.Password, SMTPPassword: a.SMTPPassword})
}

func verifyMailbox(ctx context.Context, a mailbox.Account) error {
	if err := mailbox.Verify(ctx, a); err != nil {
		return err
	}
	if a.SMTPHost != "" {
		return mailbox.VerifySMTP(ctx, a)
	}
	return nil
}

type RemoveInput struct {
	Email  string `json:"email"`
	Revoke bool   `json:"revoke,omitempty"`
}

func (s *Service) Disconnect(ctx context.Context, r RemoveInput) Status {
	s.write.Lock()
	defer s.write.Unlock()
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	d := s.read()
	if _, ok := d.Servers[r.Email]; !ok {
		return Status{missingAccount}
	}
	if a, _ := d.account(r.Email); a.Google && r.Revoke {
		secret, err := s.secret(d, r.Email)
		if err != nil || secret.Token == nil {
			return Status{keyError}
		}
		if err := googlemail.Revoke(ctx, *secret.Token); err != nil {
			return Status{err.Error()}
		}
	}
	if err := s.update(func(d *store) {
		d.Accounts = slices.DeleteFunc(d.Accounts, func(a Account) bool { return a.Email == r.Email })
		delete(d.Servers, r.Email)
		delete(d.Secrets, r.Email)
		delete(d.Contacts, r.Email)
		delete(d.Categories, r.Email)
		d.Chats = slices.DeleteFunc(d.Chats, func(c Chat) bool { return c.Email == r.Email })
		if d.Prefs.Email == r.Email {
			d.Prefs.Email = d.Accounts[0].Email
		}
	}); err != nil {
		return Status{diskError}
	}
	if err := keyring.Delete(s.vault(), d.secretID(r.Email)); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return Status{"账号已移除，请在钥匙串中手动清除该邮箱的授权码"}
	}
	return Status{}
}

func (s *Service) credentials(ctx context.Context, d store, email string) (mailbox.Account, error) {
	server, ok := d.Servers[email]
	if !ok {
		return server, errors.New(missingAccount)
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if s.read().secretID(email) != d.secretID(email) {
		return server, errors.New(missingAccount)
	}
	secret, err := s.secret(d, email)
	if err != nil {
		return server, err
	}
	if secret.Token == nil {
		server.Password, server.SMTPPassword = secret.Password, secret.SMTPPassword
		return server, nil
	}
	client, err := s.googleClient(d)
	if err != nil {
		return server, err
	}
	if secret.Token.Email != email {
		return server, errors.New(missingAccount)
	}
	token, err := client.Refresh(ctx, *secret.Token)
	if err != nil {
		return server, err
	}
	if token != *secret.Token {
		secret.Token = &token
		raw, _ := json.Marshal(secret)
		if keyring.Set(s.vault(), d.secretID(email), string(raw)) != nil {
			return server, errors.New(keyError)
		}
	}
	server.OAuthToken = token.AccessToken
	return server, nil
}

type ConfigureInput struct {
	URL    string `json:"url"`
	Name   string `json:"name"`
	Secret string `json:"secret"`
}

func (s *Service) Configure(_ context.Context, r ConfigureInput) Status {
	s.write.Lock()
	defer s.write.Unlock()
	next := Model{URL: strings.TrimSpace(r.URL), Name: strings.TrimSpace(r.Name), Key: r.Secret != ""}
	if next != (Model{}) {
		u, err := url.Parse(next.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || next.Name == "" {
			return Status{"请填写有效的模型地址和模型名称"}
		}
		local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
		if u.Scheme != "https" && !(local && u.Scheme == "http") {
			return Status{"远程模型地址需使用 HTTPS"}
		}
	}
	old := s.read().Model
	if old.Key && !next.Key && next.URL == old.URL {
		next.Key = true
	}
	if r.Secret != "" {
		if err := keyring.Set(s.vault(), "model:"+next.URL, r.Secret); err != nil {
			return Status{keyError}
		}
	}
	if err := s.update(func(d *store) { d.Model = next }); err != nil {
		return Status{diskError}
	}
	if old.Key && old.URL != next.URL {
		if err := keyring.Delete(s.vault(), "model:"+old.URL); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return Status{"设置已更新，请在钥匙串中清除原模型密钥"}
		}
	}
	return Status{}
}
func (s *Service) model(m Model) (compose.Config, error) {
	cfg := compose.Config{BaseURL: m.URL, Model: m.Name}
	if m.Key {
		token, err := keyring.Get(s.vault(), "model:"+m.URL)
		if err != nil {
			return cfg, errors.New(keyError)
		}
		cfg.APIKey = token
	}
	return cfg, nil
}

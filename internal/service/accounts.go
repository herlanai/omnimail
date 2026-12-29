package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcache"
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
	SkipTest     bool            `json:"skipTest,omitempty"`
	Edit         bool            `json:"edit,omitempty"`
}

// A fresh key per change keeps the previous host and its credentials paired
// even if saving a new workspace fails.
type accountSecret struct {
	Password, SMTPPassword string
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
	a.Password, a.SMTPPassword = "", ""
	next := Account{Email: a.Email, Name: name}
	key := "mail:" + id()
	raw, err := json.Marshal(secret)
	if err != nil || keyring.Set(s.vault(), key, string(raw)) != nil {
		return Status{keyError}
	}
	old := ""
	before := s.read()
	prev, existed := before.Servers[a.Email]
	changing := existed && (!sameIncoming(prev, a) || prev.DraftsFolder != a.DraftsFolder)
	var restored []mailbox.Message
	if !existed {
		before.CacheIDs = maps.Clone(before.CacheIDs)
		before.CacheIDs[a.Email] = id()
		if _, err = s.loadIndex(before.cacheOwner(a.Email), false); err != nil {
			keyring.Delete(s.vault(), key)
			return Status{cacheError}
		}
	}
	if changing && a.Protocol == "pop3" {
		restored, err = s.loadIndex(before.cacheOwner(a.Email), true)
		if err != nil {
			keyring.Delete(s.vault(), key)
			return Status{cacheError}
		}
	}
	var invalidate []string
	if changing && protocol(prev) == "imap" {
		for _, m := range before.Messages[a.Email] {
			invalidate = append(invalidate, m.ID)
		}
	}
	if err = s.changeMail(a.Email, nil, invalidate, func(d *store) {
		if _, ok := d.Servers[a.Email]; ok {
			old = d.secretID(a.Email)
			// A UID or local draft ID belongs to its original mail store.
			// Keep chat content but never overwrite a draft on another server.
			if changing {
				d.Messages[a.Email] = restored
				delete(d.cacheFailed, a.Email)
				for i, chat := range d.Chats {
					if chat.Email == a.Email {
						d.Chats[i].Saved = false
						d.Chats[i].MessageID = ""
					}
				}
			}
			for i, acc := range d.Accounts {
				if acc.Email == a.Email {
					d.Accounts[i] = next
				}
			}
		} else {
			d.Accounts = append(d.Accounts, next)
			d.CacheIDs[a.Email] = before.CacheIDs[a.Email]
		}
		if d.Secrets == nil {
			d.Secrets = map[string]string{}
		}
		d.Secrets[a.Email] = key
		d.Servers[a.Email] = a
		d.Prefs.Email = a.Email
	}); err != nil {
		keyring.Delete(s.vault(), key)
		if !existed {
			_ = mailcache.Remove(s.mailRoot(), before.cacheOwner(a.Email))
		}
		return Status{diskError}
	}
	s.wakeWatcher()
	if old != "" {
		keyring.Delete(s.vault(), old)
	}
	return Status{}
}

// Before protocol selection was available, the empty value meant IMAP.
func protocol(a mailbox.Account) string {
	if a.Protocol == "" {
		return "imap"
	}
	return a.Protocol
}

func sameIncoming(a, b mailbox.Account) bool {
	return protocol(a) == protocol(b) && a.IncomingStartTLS == b.IncomingStartTLS &&
		a.Host == b.Host && a.Port == b.Port && a.Username == b.Username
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
	a.Protocol = protocol(a)
	a.DraftsFolder = strings.TrimSpace(a.DraftsFolder)
	if a.Protocol == "pop3" {
		a.DraftsFolder = ""
	}
	if a.Port == 0 {
		if a.Protocol == "pop3" {
			a.Port = 995
			if a.IncomingStartTLS {
				a.Port = 110
			}
		} else {
			a.Port = 993
			if a.IncomingStartTLS {
				a.Port = 143
			}
		}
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
	if r.Edit && (!ok || existing.Local || existing.Email != a.Email) {
		return Status{missingAccount}
	}
	if strings.HasSuffix(strings.ToLower(a.Email), "@example.com") {
		return Status{"请填写真实邮箱地址"}
	}
	if strings.ContainsAny(r.Name, "\x00\r\n") || len(r.Name) > 240 {
		return Status{"请检查发件人名称"}
	}
	a.Password, a.SMTPPassword = r.Password, r.SMTPPassword
	if r.Edit && existing.Google && r.Password == "" {
		return Status{appPasswordRequired}
	}
	if r.Edit && !existing.Google {
		old := d.Servers[a.Email]
		sameIn := sameIncoming(old, a)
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
	if err := mailbox.ValidateAccount(a); err != nil {
		return Status{err.Error()}
	}
	if !save || !r.SkipTest {
		if err := verifyMailbox(ctx, a); err != nil {
			return Status{err.Error()}
		}
	}
	if ctx.Err() != nil {
		return Status{"操作已取消，请刷新后重试"}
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
	Email string `json:"email"`
}

func (s *Service) Disconnect(ctx context.Context, r RemoveInput) Status {
	s.write.Lock()
	defer s.write.Unlock()
	d := s.read()
	if _, ok := d.Servers[r.Email]; !ok {
		return Status{missingAccount}
	}
	if err := s.update(func(d *store) {
		d.Accounts = slices.DeleteFunc(d.Accounts, func(a Account) bool { return a.Email == r.Email })
		delete(d.Servers, r.Email)
		delete(d.Messages, r.Email)
		delete(d.CacheIDs, r.Email)
		delete(d.cacheFailed, r.Email)
		delete(d.revision, r.Email)
		delete(d.Secrets, r.Email)
		delete(d.Contacts, r.Email)
		delete(d.Categories, r.Email)
		delete(d.Folders, r.Email)
		delete(d.Pins, r.Email)
		d.Chats = slices.DeleteFunc(d.Chats, func(c Chat) bool { return c.Email == r.Email })
		if d.Prefs.Email == r.Email {
			d.Prefs.Email = ""
			if len(d.Accounts) > 0 {
				d.Prefs.Email = d.visibleAccounts()[0].Email
			}
		}
	}); err != nil {
		return Status{diskError}
	}
	s.wakeWatcher()
	cacheErr := errors.Join(mailcache.Remove(s.mailRoot(), d.owner(r.Email, "pop3")),
		mailcache.Remove(s.mailRoot(), d.owner(r.Email, "imap")), os.RemoveAll(s.legacyPOPDir(r.Email)))
	if err := keyring.Delete(s.vault(), d.secretID(r.Email)); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return Status{"账号已移除，请在钥匙串中手动清除该邮箱的授权码"}
	}
	if cacheErr != nil {
		return Status{"账号已移除，但未能清除本机邮件缓存"}
	}
	return Status{}
}

const appPasswordRequired = "请编辑此邮箱并填写 Gmail 应用专用密码"

func (s *Service) credentials(ctx context.Context, d store, email string) (mailbox.Account, error) {
	server, ok := d.Servers[email]
	if !ok || s.read().secretID(email) != d.secretID(email) {
		return server, errors.New(missingAccount)
	}
	if acc, _ := d.account(email); acc.Google {
		// Old OAuth tokens are never loaded, refreshed or reused as passwords.
		return server, errors.New(appPasswordRequired)
	}
	if err := ctx.Err(); err != nil {
		return server, err
	}
	secret, err := s.secret(d, email)
	if err != nil {
		return server, err
	}
	server.Password, server.SMTPPassword = secret.Password, secret.SMTPPassword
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

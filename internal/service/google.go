package service

import (
	"context"
	"errors"
	"github.com/herlanai/omnigo/omniwindow/system"
	"github.com/herlanai/omnimail/internal/googlemail"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/zalando/go-keyring"
	"strings"
)

func (s *Service) googleClient(d store) (googlemail.Client, error) {
	c := googlemail.Client{ClientID: d.GoogleClientID}
	if c.ClientID == "" {
		return c, errors.New("请先配置 Google 桌面应用")
	}
	secret, err := keyring.Get(s.vault(), "google:"+c.ClientID)
	if err != nil {
		return c, errors.New(keyError)
	}
	c.ClientSecret = secret
	return c, c.Validate()
}

func (s *Service) ConfigureGoogle(_ context.Context, c googlemail.Client) Status {
	s.write.Lock()
	defer s.write.Unlock()
	c.ClientID = strings.TrimSpace(c.ClientID)
	c.ClientSecret = strings.TrimSpace(c.ClientSecret)
	if err := c.Validate(); err != nil {
		return Status{err.Error()}
	}
	d := s.read()
	if d.GoogleClientID != c.ClientID {
		for _, a := range d.Accounts {
			if a.Google {
				return Status{"更换 OAuth 应用前请先移除已授权的 Google 账号"}
			}
		}
	}
	if c.ClientSecret == "" {
		if c.ClientID != d.GoogleClientID {
			return Status{"请填写 Google Client Secret"}
		}
		if _, err := s.googleClient(d); err != nil {
			return Status{err.Error()}
		}
		return Status{}
	}
	if keyring.Set(s.vault(), "google:"+c.ClientID, c.ClientSecret) != nil {
		return Status{keyError}
	}
	if c.ClientID == d.GoogleClientID {
		return Status{}
	}
	if err := s.update(func(d *store) { d.GoogleClientID = c.ClientID }); err != nil {
		keyring.Delete(s.vault(), "google:"+c.ClientID)
		return Status{diskError}
	}
	if d.GoogleClientID != "" {
		keyring.Delete(s.vault(), "google:"+d.GoogleClientID)
	}
	return Status{}
}

type OAuthAttempt struct {
	ID    string `json:"id"`
	Email string `json:"email,omitempty"`
}

func (s *Service) CancelGoogle(_ context.Context, r OAuthAttempt) Status {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.cancel != nil && s.attempt == r.ID {
		s.cancel()
	}
	return Status{}
}

func (s *Service) ConnectGoogle(ctx context.Context, r OAuthAttempt) Status {
	s.authMu.Lock()
	if r.ID == "" || s.cancel != nil {
		s.authMu.Unlock()
		return Status{"已有 Google 授权正在进行"}
	}
	ctx, cancel := context.WithCancel(ctx)
	s.attempt, s.cancel = r.ID, cancel
	s.authMu.Unlock()
	defer func() { cancel(); s.authMu.Lock(); s.attempt, s.cancel = "", nil; s.authMu.Unlock() }()
	d := s.read()
	client, err := s.googleClient(d)
	if err != nil {
		return Status{err.Error()}
	}
	token, err := client.Authorize(ctx, func(url string) error { return system.OpenURL(ctx, url) })
	if err != nil {
		return Status{err.Error()}
	}
	if r.Email != "" && !strings.EqualFold(r.Email, token.Email) {
		return Status{"请选择原 Google 账号重新授权"}
	}
	a := mailbox.Account{Email: token.Email, Host: "imap.gmail.com", Port: 993, SMTPHost: "smtp.gmail.com", SMTPPort: 465, OAuthToken: token.AccessToken}
	if err = verifyMailbox(ctx, a); err != nil {
		return Status{err.Error()}
	}
	s.write.Lock()
	defer s.write.Unlock()
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	current := s.read()
	if ctx.Err() != nil || current.GoogleClientID != client.ClientID {
		return Status{"Google 授权已取消，请重试"}
	}
	account, ok := current.account(token.Email)
	if r.Email != "" {
		if !ok || !account.Google || current.secretID(r.Email) != d.secretID(r.Email) {
			return Status{missingAccount}
		}
		a.Email = account.Email
		token.Email = a.Email
	} else if ok {
		return Status{"该邮箱已经添加"}
	}
	return s.storeAccount(a, account.Name, accountSecret{Token: &token})
}

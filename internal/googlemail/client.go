// Package googlemail authorizes desktop Gmail accounts. The caller owns storage
// of client credentials and tokens. They must stay out of renderer responses.
package googlemail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	authURL    = "https://accounts.google.com/o/oauth2/v2/auth"
	tokenURL   = "https://oauth2.googleapis.com/token"
	revokeURL  = "https://oauth2.googleapis.com/revoke"
	profileURL = "https://gmail.googleapis.com/gmail/v1/users/me/profile"
	mailScope  = "https://mail.google.com/"
)

type Client struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
}

type Token struct {
	Email        string    `json:"email"`
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	Expiry       time.Time `json:"expiry"`
}

var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+\.apps\.googleusercontent\.com$`)

func (c Client) Validate() error {
	if len(c.ClientID) > 300 || !clientIDPattern.MatchString(c.ClientID) {
		return errors.New("请填写 Google 桌面应用的 OAuth Client ID")
	}
	if len(c.ClientSecret) > 500 || strings.IndexFunc(c.ClientSecret, unicode.IsControl) >= 0 || strings.Contains(c.ClientSecret, " ") {
		return errors.New("请检查 Google 桌面应用的 Client Secret")
	}
	return nil
}

func (c Client) Authorize(ctx context.Context, open func(string) error) (Token, error) {
	if err := c.Validate(); err != nil {
		return Token{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	grant, err := c.authorizationCode(ctx, open)
	if err != nil {
		return Token{}, err
	}
	t, err := c.exchange(ctx, grant, Token{})
	if err != nil {
		return Token{}, err
	}
	t.Email, err = profile(ctx, t.AccessToken)
	if err != nil {
		return Token{}, err
	}
	return t, nil
}

// Refresh reuses an unexpired token with a margin for the next IMAP connection.
// Store the returned token only on success. A refresh may rotate both values.
func (c Client) Refresh(ctx context.Context, t Token) (Token, error) {
	if err := c.Validate(); err != nil {
		return Token{}, err
	}
	if ctx.Err() != nil {
		return Token{}, errCanceled
	}
	if validToken(t.AccessToken) && time.Until(t.Expiry) > time.Minute {
		return t, nil
	}
	if !validToken(t.RefreshToken) {
		return Token{}, errors.New("Google 授权已失效，请重新登录")
	}
	return c.exchange(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.RefreshToken}}, t)
}

var errCanceled = errors.New("Google 授权操作已超时或取消")

func validToken(s string) bool {
	return s != "" && len(s) <= 8192 && strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.Contains(s, " ")
}

// Use fixed HTTPS endpoints and never forward an authorization header or POST
// body through a redirect. Upstream errors can contain credentials and URLs.
func request(ctx context.Context, endpoint string, form url.Values, access string) (int, []byte, error) {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, errors.New("无法创建 Google 授权请求")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, errCanceled
		}
		return 0, nil, errors.New("无法连接 Google 服务，请检查网络后重试")
	}
	defer resp.Body.Close()
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if ctx.Err() != nil {
		return 0, nil, errCanceled
	}
	if err != nil || len(raw) > limit {
		return 0, nil, errors.New("Google 返回的内容无效，请重试")
	}
	return resp.StatusCode, raw, nil
}

func (c Client) exchange(ctx context.Context, form url.Values, previous Token) (Token, error) {
	refresh := form.Get("grant_type") == "refresh_token"
	form.Set("client_id", c.ClientID)
	if c.ClientSecret != "" {
		form.Set("client_secret", c.ClientSecret)
	}
	started := time.Now()
	status, raw, err := request(ctx, tokenURL, form, "")
	if err != nil {
		return Token{}, err
	}
	var result struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int64  `json:"expires_in"`
		Type    string `json:"token_type"`
		Scope   string `json:"scope"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &result) != nil || status != http.StatusOK || result.Error != "" {
		if result.Error == "invalid_client" {
			return Token{}, errors.New("Google 拒绝了应用凭据，请检查桌面应用的 Client ID 和 Client Secret")
		}
		if refresh {
			return Token{}, errors.New("无法刷新 Google 授权，请重新登录")
		}
		return Token{}, errors.New("Google 授权码交换失败，请检查桌面应用配置后重新登录")
	}
	if !validToken(result.Access) || !strings.EqualFold(result.Type, "Bearer") || result.Expires <= 0 || result.Expires > 86400 {
		return Token{}, errors.New("Google 未返回有效的访问令牌，请重新登录")
	}
	// Google may omit unchanged fields when the refresh grant is used.
	if (!refresh || result.Scope != "") && !slices.Contains(strings.Fields(result.Scope), mailScope) {
		return Token{}, errors.New("请重新登录 Google 并勾选完整的 Gmail 邮件权限")
	}
	if refresh && result.Refresh == "" {
		result.Refresh = previous.RefreshToken
	}
	if !validToken(result.Refresh) {
		return Token{}, errors.New("未获得 Gmail 离线授权，请重新登录 Google")
	}
	return Token{Email: previous.Email, AccessToken: result.Access, RefreshToken: result.Refresh, Expiry: started.Add(time.Duration(result.Expires) * time.Second)}, nil
}

func profile(ctx context.Context, access string) (string, error) {
	status, raw, err := request(ctx, profileURL, nil, access)
	if err != nil {
		return "", err
	}
	switch status {
	case http.StatusOK:
	case http.StatusForbidden:
		return "", errors.New("Gmail 拒绝访问，请确认该 Google Cloud 项目已启用 Gmail API，且账号允许邮件访问")
	case http.StatusTooManyRequests:
		return "", errors.New("Gmail 请求过于频繁，请稍后重试")
	default:
		return "", errors.New("暂时无法读取 Gmail 账号，请稍后重新登录")
	}
	var p struct {
		Email string `json:"emailAddress"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return "", errors.New("Gmail 账号响应无效，请检查网络后重试")
	}
	a, err := mail.ParseAddress(p.Email)
	if err != nil || a.Address != p.Email || len(p.Email) > 254 || strings.IndexFunc(p.Email, unicode.IsControl) >= 0 {
		return "", errors.New("Google 未返回有效的 Gmail 邮箱地址")
	}
	return p.Email, nil
}

// Revoke is idempotent when the user already removed access in Google.
func Revoke(ctx context.Context, t Token) error {
	value := t.RefreshToken
	if value == "" {
		value = t.AccessToken
	}
	if value == "" {
		return nil
	}
	status, raw, err := request(ctx, revokeURL, url.Values{"token": {value}}, "")
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		return nil
	}
	var result struct {
		Error string `json:"error"`
	}
	if status == http.StatusBadRequest && json.Unmarshal(raw, &result) == nil && result.Error == "invalid_token" {
		return nil
	}
	return errors.New("Google 授权撤销失败，请稍后重试")
}

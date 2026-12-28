package googlemail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/herlanai/omnimail/assets"
)

func nonce() string {
	var value [32]byte
	rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

type callback struct {
	code   string
	denied bool
}

//go:embed callback.html
var callbackHTML string

var callbackPage = template.Must(template.New("callback").Parse(callbackHTML))

func prefersChinese(header string) bool {
	var zh bool
	var best float64
	for _, part := range strings.Split(header, ",") {
		tag, quality, hasQuality := strings.Cut(strings.TrimSpace(strings.ToLower(part)), ";")
		q := 1.0
		if hasQuality {
			value, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(quality), "q="), 64)
			if err != nil || value < 0 || value > 1 {
				continue
			}
			q = value
		}
		if tag != "" && q > best {
			best = q
			zh = tag == "zh" || strings.HasPrefix(tag, "zh-")
		}
	}
	return zh
}

func writeCallbackPage(w http.ResponseWriter, r *http.Request, denied bool) {
	zh := prefersChinese(r.Header.Get("Accept-Language"))
	title, message := "Google sign-in received", "You can close this tab and return to OmniMail to check your connection."
	switch {
	case zh && denied:
		title, message = "已取消 Google 登录", "可以关闭此页面，返回 OmniMail 重新登录。"
	case zh:
		title, message = "已收到 Google 授权", "可以关闭此页面，返回 OmniMail 查看连接结果。"
	case denied:
		title, message = "Google sign-in canceled", "You can close this tab and return to OmniMail to try again."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	// The page contains only built-in copy. Never pass the code or other
	// callback parameters to the template.
	_ = callbackPage.Execute(w, struct {
		Title, Message  string
		Chinese, Denied bool
		Mark            template.URL
	}{title, message, zh, denied, template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(assets.Mark))})
}

func (c Client) authorizationCode(ctx context.Context, open func(string) error) (url.Values, error) {
	if ctx.Err() != nil {
		return nil, errCanceled
	}
	if open == nil {
		return nil, errors.New("无法打开系统浏览器")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("无法启动本地 Google 登录回调，请检查系统网络权限")
	}
	defer listener.Close()
	const path = "/oauth/callback"
	host := listener.Addr().String()
	redirect := "http://" + host + path
	state, verifier := nonce(), nonce()
	digest := sha256.Sum256([]byte(verifier))
	params := url.Values{
		"client_id":             {c.ClientID},
		"response_type":         {"code"},
		"scope":                 {mailScope},
		"redirect_uri":          {redirect},
		"access_type":           {"offline"},
		"prompt":                {"consent select_account"},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(digest[:])},
		"code_challenge_method": {"S256"},
	}

	// Malformed requests must not consume a login attempt. Only the first
	// valid response for this exact loopback origin and state is accepted.
	received := make(chan callback, 1)
	var once sync.Once
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			if r.Method != http.MethodGet || r.Host != host || r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			q, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
				http.Error(w, "登录校验失败，请返回 OmniMail 重新登录", http.StatusBadRequest)
				return
			}
			response := callback{code: q.Get("code"), denied: q.Get("error") != ""}
			if len(q["code"])+len(q["error"]) != 1 || (response.code == "" && !response.denied) {
				http.Error(w, "无效的授权响应", http.StatusBadRequest)
				return
			}
			writeCallbackPage(w, r, response.denied)
			once.Do(func() { received <- response })
		}),
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		server.Serve(listener)
	}()
	defer func() {
		// Let the callback page finish writing before closing the listener.
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if server.Shutdown(shutdown) != nil {
			server.Close()
		}
	}()
	opened := make(chan error, 1)
	go func() { opened <- open(authURL + "?" + params.Encode()) }()
	for {
		select {
		case <-ctx.Done():
			return nil, errCanceled
		case <-stopped:
			return nil, errors.New("本地 Google 登录服务已停止，请重试")
		case err := <-opened:
			if err != nil {
				return nil, errors.New("无法打开系统浏览器，请检查默认浏览器设置")
			}
		case response := <-received:
			if response.denied {
				return nil, errors.New("已取消 Google 授权，请重新登录")
			}
			return url.Values{
				"grant_type":    {"authorization_code"},
				"code":          {response.code},
				"redirect_uri":  {redirect},
				"code_verifier": {verifier},
			}, nil
		}
	}
}

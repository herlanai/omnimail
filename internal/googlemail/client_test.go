package googlemail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

var desktop = Client{ClientID: "123-test.apps.googleusercontent.com", ClientSecret: "private-test-client"}

// All outbound Google API calls terminate in the in-memory handler. The only
// TCP traffic in these tests is a browser callback on 127.0.0.1.
type mockTransport http.HandlerFunc

func (serve mockTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	w := httptest.NewRecorder()
	serve(w, r)
	return w.Result(), nil
}

func mockGoogle(t *testing.T, serve mockTransport) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = serve
	t.Cleanup(func() { http.DefaultTransport = original })
}

func TestValidate(t *testing.T) {
	for _, c := range []Client{desktop, {ClientID: desktop.ClientID}} {
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []Client{{}, {ClientID: ".apps.googleusercontent.com"}, {ClientID: desktop.ClientID + ".invalid"}, {ClientID: desktop.ClientID, ClientSecret: "private\nsecret"}} {
		if err := c.Validate(); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("missing or unsafe configuration error")
		}
	}
}

// Respond to the actual listener, with the same checks a system browser would
// exercise. Reject a non-loopback redirect before opening any connection.
func callbackRequest(ctx context.Context, redirect, host string, values url.Values, status int) error {
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "/oauth/callback" {
		return errors.New("expected an ephemeral loopback callback")
	}
	u.RawQuery = values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	if host != "" {
		req.Host = host
	}
	transport := &http.Transport{DisableKeepAlives: true}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status || resp.Header.Get("Cache-Control") != "no-store" || strings.Contains(string(body), "private-test") {
		return errors.New("incorrect callback status, headers or response body")
	}
	return nil
}

func TestDesktopAuthorization(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	browserParams := make(chan url.Values, 1)
	mockGoogle(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.String() {
		case tokenURL:
			params := <-browserParams
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			v := r.PostForm
			verifier := v.Get("code_verifier")
			digest := sha256.Sum256([]byte(verifier))
			if r.Method != "POST" || len(verifier) < 43 || base64.RawURLEncoding.EncodeToString(digest[:]) != params.Get("code_challenge") || verifier == params.Get("state") {
				t.Error("invalid PKCE exchange")
			}
			if v.Get("code") != "private-test-code" || v.Get("grant_type") != "authorization_code" || v.Get("redirect_uri") != params.Get("redirect_uri") || v.Get("client_id") != desktop.ClientID || v.Get("client_secret") != desktop.ClientSecret {
				t.Error("invalid authorization request")
			}
			io.WriteString(w, `{"access_token":"private-test-access","refresh_token":"private-test-refresh","expires_in":3600,"token_type":"Bearer","scope":"https://mail.google.com/"}`)
		case profileURL:
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private-test-access" {
				t.Error("missing Gmail profile authorization")
			}
			io.WriteString(w, `{"emailAddress":"test@example.org"}`)
		default:
			t.Error("unexpected request")
			w.WriteHeader(http.StatusNotFound)
		}
	})
	finished := make(chan error, 1)
	tok, err := desktop.Authorize(ctx, func(raw string) (err error) {
		defer func() { finished <- err }()
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		v := u.Query()
		if !strings.HasPrefix(raw, authURL+"?") || strings.Contains(raw, desktop.ClientSecret) || v.Get("client_id") != desktop.ClientID || v.Get("code_challenge_method") != "S256" || v.Get("scope") != mailScope || v.Get("access_type") != "offline" || len(v.Get("state")) < 32 {
			return errors.New("invalid authorization URL")
		}
		browserParams <- v
		redirect := v.Get("redirect_uri")
		p := url.Values{"code": {"private-test-code"}, "state": {"wrong"}}
		if err := callbackRequest(ctx, redirect, "", p, http.StatusBadRequest); err != nil {
			return err
		}
		p.Set("state", v.Get("state"))
		if err := callbackRequest(ctx, redirect, "invalid.example.org", p, http.StatusNotFound); err != nil {
			return err
		}
		p.Add("state", "duplicate")
		if err := callbackRequest(ctx, redirect, "", p, http.StatusBadRequest); err != nil {
			return err
		}
		p.Set("state", v.Get("state"))
		return callbackRequest(ctx, redirect, "", p, http.StatusOK)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if tok.Email != "test@example.org" || tok.AccessToken != "private-test-access" || tok.RefreshToken != "private-test-refresh" || time.Until(tok.Expiry) < 59*time.Minute {
		t.Fatal("incomplete authorization")
	}
}

func TestAuthorizationStops(t *testing.T) {
	mockGoogle(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected token exchange") })
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	_, err := desktop.Authorize(ctx, func(raw string) error {
		u, _ := url.Parse(raw)
		p := u.Query()
		return callbackRequest(ctx, p.Get("redirect_uri"), "", url.Values{"state": {p.Get("state")}, "error": {"access_denied"}}, http.StatusOK)
	})
	if err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatalf("expected denial, got %v", err)
	}
	_, err = desktop.Authorize(ctx, func(string) error { return errors.New("private-test-open") })
	if err == nil || strings.Contains(err.Error(), "private-test") {
		t.Fatal("unsafe browser error")
	}
	cancelable, stop := context.WithCancel(ctx)
	defer stop()
	_, err = desktop.Authorize(cancelable, func(string) error { stop(); return nil })
	if !errors.Is(err, errCanceled) {
		t.Fatalf("cancel ignored: %v", err)
	}
	expired, expire := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer expire()
	_, err = desktop.Authorize(expired, func(string) error { t.Error("opened browser after timeout"); return nil })
	if !errors.Is(err, errCanceled) {
		t.Fatal("deadline ignored")
	}
}

func TestRefreshAndRevoke(t *testing.T) {
	calls := 0
	mockGoogle(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.RawQuery != "" || r.ParseForm() != nil {
			t.Error("expected POST form")
		}
		switch r.URL.String() {
		case tokenURL:
			if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "private-test-refresh" || r.PostForm.Get("client_secret") != desktop.ClientSecret {
				t.Error("invalid refresh grant")
			}
			if calls == 1 {
				io.WriteString(w, `{"access_token":"next","expires_in":3600,"token_type":"Bearer"}`)
			} else {
				io.WriteString(w, `{"access_token":"third","refresh_token":"rotated","expires_in":3600,"token_type":"Bearer"}`)
			}
		case revokeURL:
			if r.PostForm.Get("token") != "rotated" {
				t.Error("expected revocation of latest refresh token")
			}
			if calls > 3 {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"error":"invalid_token"}`)
			}
		default:
			t.Error("unexpected request")
		}
	})
	ctx := t.Context()
	prior := Token{Email: "test@example.org", AccessToken: "current", RefreshToken: "private-test-refresh", Expiry: time.Now().Add(time.Hour)}
	if fresh, err := desktop.Refresh(ctx, prior); err != nil || fresh != prior || calls != 0 {
		t.Fatal("valid token was not reused")
	}
	prior.Expiry = time.Now().Add(-time.Second)
	next, err := desktop.Refresh(ctx, prior)
	if err != nil || next.AccessToken != "next" || next.RefreshToken != prior.RefreshToken || next.Email != prior.Email {
		t.Fatal("refresh did not preserve account", err)
	}
	next.Expiry = time.Now().Add(5 * time.Second)
	rotated, err := desktop.Refresh(ctx, next)
	if err != nil || rotated.RefreshToken != "rotated" || rotated.AccessToken != "third" {
		t.Fatal("refresh did not rotate", err)
	}
	for range 2 {
		if err := Revoke(ctx, rotated); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 4 {
		t.Fatalf("got %d API calls", calls)
	}
}

func TestInvalidResponsesArePrivate(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, body string
		status               int
	}{
		{"scope", tokenURL, `{"token_type":"Bearer","access_token":"private-test-access","refresh_token":"private-test-refresh","expires_in":3600,"scope":"openid"}`, 200},
		{"offline", tokenURL, `{"token_type":"Bearer","access_token":"private-test-access","expires_in":3600,"scope":"https://mail.google.com/"}`, 200},
		{"client", tokenURL, `{"error":"invalid_client","error_description":"private-test-secret"}`, 400},
		{"redirect", tokenURL, "private-test-redirect", 307},
		{"oversize", tokenURL, strings.Repeat("private-test", 65536/10), 200},
		{"profile", profileURL, `{"emailAddress":"private-test-invalid"}`, 200},
		{"permission", profileURL, `{"error":"private-test-access"}`, 403},
		{"revoke", revokeURL, "private-test-refresh", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mockGoogle(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.String() != tc.endpoint {
					t.Error("followed redirect")
				}
				w.Header().Set("Location", "https://invalid.example.org")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			var err error
			switch tc.endpoint {
			case tokenURL:
				_, err = desktop.exchange(t.Context(), url.Values{"grant_type": {"authorization_code"}}, Token{})
			case profileURL:
				_, err = profile(t.Context(), "private-test-access")
			case revokeURL:
				err = Revoke(t.Context(), Token{AccessToken: "private-test-access"})
			}
			if err == nil || strings.Contains(err.Error(), "private-test") {
				t.Error("missing or unsafe Google API error")
			}
		})
	}
}

func TestCallbackLanguageAndPrivacy(t *testing.T) {
	for _, tc := range []struct {
		accept string
		denied bool
		title  string
	}{
		{"", false, "Google sign-in received"},
		{"en-US,en;q=0.9,zh;q=0.8", true, "Google sign-in canceled"},
		{"zh-Hans-CN,zh;q=0.9,en;q=0.8", false, "已收到 Google 授权"},
		{"en-US;q=0.7,zh-CN;q=0.9", true, "已取消 Google 登录"},
		{"zh;q=0", false, "Google sign-in received"},
	} {
		r := httptest.NewRequest("GET", "/oauth/callback?code=private-test-code", nil)
		r.Header.Set("Accept-Language", tc.accept)
		w := httptest.NewRecorder()
		writeCallbackPage(w, r, tc.denied)
		page := w.Body.String()
		if !strings.Contains(page, `<img src="data:image/png;base64,`) || !strings.Contains(w.Header().Get("Content-Security-Policy"), "img-src data:;") {
			t.Fatal("the callback must embed its logo without contacting an external server")
		}
		if !strings.Contains(page, "<h1>"+tc.title+"</h1>") || !strings.Contains(page, "</html>") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
			t.Fatalf("invalid callback page for %q", tc.accept)
		}
		for _, forbidden := range []string{"private-test", "<script", "http://", "https://", "ZgotmplZ"} {
			if strings.Contains(page, forbidden) {
				t.Errorf("callback contains %q", forbidden)
			}
		}
	}
}

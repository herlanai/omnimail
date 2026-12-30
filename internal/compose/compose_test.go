package compose

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	personal = "lin@example.com"
	work     = "studio@example.com"
	siyuan   = "siyuan@example.com"
	xia      = "xia@example.com"
)

func request(text string) Request {
	return Request{
		Text: text, Selected: personal,
		Accounts: []Address{{"个人邮箱", personal}, {"工作邮箱", work}},
		Contacts: []Address{{"陈思远", siyuan}, {"林夏", xia}},
	}
}

func local(t *testing.T, req Request, ready bool) Draft {
	t.Helper()
	res, err := Compose(t.Context(), req, Config{})
	if err != nil || res.Draft == nil || res.Ready != ready || res.Reply == "" {
		t.Fatalf("%q: %+v err=%v, want ready=%v", req.Text, res, err, ready)
	}
	return *res.Draft
}

func TestOfflineDrafts(t *testing.T) {
	for _, tc := range []struct{ text, from, to, subject, body string }{
		{"我要给 abc@xyz.com 写个邮件，主题是周会，用 studio@example.com 邮箱来写", work, "abc@xyz.com", "周会", "「周会」"},
		{"给陈思远写一封会议邀请，主题是产品评审会，邀请他周五下午三点在线讨论新版方案。", personal, siyuan, "产品评审会", "想邀请你周五下午三点在线讨论新版方案。"},
		{"给陈思远写封邮件，约他周五下午讨论新方案", personal, siyuan, "周五下午讨论新方案", "想约你周五下午讨论新方案。"},
		{"给林夏写一封邮件，主题是项目进度跟进，问她本周能否完成设计稿。", personal, xia, "项目进度跟进", "你本周能否完成设计稿？"},
		{"给陈思远写一封邮件，主题是商务合作，邀请他下周讨论联合推广计划。", personal, siyuan, "商务合作", "想邀请你下周讨论联合推广计划。"},
		{"给林夏写一封感谢邮件，感谢她帮忙筹备这次发布会。", personal, xia, "感谢你帮忙筹备这次发布会", "感谢你帮忙筹备这次发布会。"},
		{"用工作邮箱给陈思远写封邮件，主题是项目进度，告诉他周五前发新版设计稿", work, siyuan, "项目进度", "周五前发新版设计稿。"},
		{"用STUDIO@example.com给design+draft@example.com写封邮件，主题是「更新，第二版」", work, "design+draft@example.com", "更新，第二版", "第二版"},
		{"收件人：jane+work@example.org\n发件人：studio@example.com\n主题：会面\n正文：请联系 joe@example.org。\n谢谢。", work, "jane+work@example.org", "会面", "请联系 joe@example.org。\n谢谢。"},
		{"给林夏写邮件，主题是内容更新，告诉她联系 leo@example.org", personal, xia, "内容更新", "联系 leo@example.org"},
		{"给林夏写邮件，主题是合同，正文是这周请查收合同，用 studio@example.com 邮箱来写", work, xia, "合同", "这周请查收合同"},
		{"studio@example.com 给林夏写邮件，主题是发票，告诉她发票已经寄出", work, xia, "发票", "发票已经寄出。"},
	} {
		t.Run(tc.subject, func(t *testing.T) {
			d := local(t, request(tc.text), true)
			if d.From != tc.from || d.To != tc.to || d.Subject != tc.subject || !strings.Contains(d.Body, tc.body) || strings.Contains(d.Body, "，，") {
				t.Errorf("%+v", d)
			}
		})
	}
}

func TestClarification(t *testing.T) {
	req := request("给林夏写一封邮件")
	req.Selected = ""
	d := local(t, req, false)
	if d.To != xia || d.From != "" || d.Subject != "" || d.Body != "" {
		t.Fatal(d)
	}
	req.Current, req.Text = &d, "工作邮箱"
	d = local(t, req, false)
	req.Text = "主题是下周会议"
	d = local(t, req, true)
	if d.From != work || d.To != xia || d.Subject != "下周会议" {
		t.Fatal(d)
	}

	req = request("用 unknown@example.com 给王强写封邮件，主题是周会")
	d = local(t, req, false)
	if d.From == personal || d.To != "" || d.Subject != "周会" {
		t.Fatal(d)
	}
	req.Current, req.Text = &d, "他的地址是 wang@example.org"
	d = local(t, req, false)
	req.Text = "改用 studio@example.com"
	d = local(t, req, true)
	if d.From != work || d.To != "wang@example.org" || d.Subject != "周会" || strings.Contains(d.Body, "王强写封") {
		t.Fatal(d)
	}
}

func TestEdits(t *testing.T) {
	req := request("用工作邮箱给陈思远写封邮件，主题是项目进度，告诉他周五前发新版设计稿")
	d := local(t, req, true)
	for _, edit := range []struct{ text, subject, want string }{
		{"语气更正式一些", "项目进度", "您好"},
		{"再简短一点", "项目进度", "周五前发新版设计稿。"},
		{"加一句期待你的回复", "项目进度", "期待你的回复。"},
		{"把周五改成周三", "项目进度", "周三前发新版设计稿。"},
		{"主题改成新版设计", "新版设计", "期待你的回复。"},
		{"正文改成我会在周一发出。", "新版设计", "我会在周一发出。"},
	} {
		previous := d
		req.Current, req.Text = &previous, edit.text
		updated := local(t, req, true)
		if previous != d || updated.From != work || updated.To != siyuan || updated.Subject != edit.subject || !strings.Contains(updated.Body, edit.want) {
			t.Fatalf("%q: %+v", edit.text, updated)
		}
		d = updated
	}
	req.Current, req.Text = &d, "直接发送"
	if local(t, req, false) != d {
		t.Fatal("send changed draft")
	}
}

func TestExplicitRecipientBeforeContactName(t *testing.T) {
	const email = "alexander@example.org"
	for _, name := range []string{"alex", "alexander"} {
		for _, text := range []string{
			"写个邮件给 " + email + "，讨论项目进度",
			"给" + email + "写封邮件，讨论项目进度",
			"Write an email to " + email + " about project progress",
		} {
			req := request(text)
			req.Contacts = []Address{{name, "someone@example.org"}, {"Alexander Smith", email}}
			d := local(t, req, true)
			if d.To != email || strings.Contains(d.Subject+d.Body, "@") || !strings.Contains(d.Body, "Alexander Smith") {
				t.Errorf("%q, contact %q: %+v", text, name, d)
			}
		}
	}
}

func TestAmbiguousAddresses(t *testing.T) {
	for _, text := range []string{
		"用公司邮箱给林夏写邮件，主题是方案",
		"给陈思远写邮件，主题是方案",
		"给 bob@example.org 和 tom@example.org 写邮件，主题是方案",
		"给 bob@ 写邮件，主题是方案",
		"给 alex@ 写邮件，主题是方案",
		"给 alexander@example.org 和 bob@example.org 写邮件，主题是方案",
		"给 设计+稿件@example.com 写邮件，主题是方案",
		"给林夏写邮件，主题是方案，用 bad@example.net",
		"用 lin@example.com 给林夏写邮件，主题是方案，用 studio@example.com",
		"给林夏和陈思远写邮件，主题是方案",
	} {
		req := request(text)
		req.Contacts = append(req.Contacts, Address{"陈思远", "other@example.org"}, Address{"alex", "alex@example.org"})
		local(t, req, false)
	}
}

func TestRoutingInEdits(t *testing.T) {
	req := request("给陈思远写封邮件，主题是项目进度，告诉他周五前发新版设计稿")
	d := local(t, req, true)
	req.Current, req.Text = &d, "收件人换成林夏"
	d = local(t, req, true)
	if d.To != xia || !strings.HasPrefix(d.Body, "林夏，你好！") {
		t.Fatal(d)
	}
	req.Text = "加一句有问题请发给 team@example.org"
	d = local(t, req, true)
	if d.To != xia || !strings.Contains(d.Body, "team@example.org") {
		t.Fatal(d)
	}
	req.Text = "改用 missing@example.org"
	d = local(t, req, false)
	req.Text = "other@example.org"
	d = local(t, req, false)
	if d.To != xia || d.From != "other@example.org" {
		t.Fatal(d)
	}
	req.Text = "工作邮箱"
	d = local(t, req, true)
	if d.From != work || d.To != xia {
		t.Fatal(d)
	}
}

func TestMissingOrInvalidFields(t *testing.T) {
	req := request("给林夏写邮件")
	req.Accounts = nil
	local(t, req, false)
	req = request("给林夏写邮件")
	req.Accounts, req.Selected = req.Accounts[:1], ""
	if d := local(t, req, false); d.From != personal || d.To != xia || d.Subject != "" {
		t.Fatal(d)
	}
	req.Text = ""
	local(t, req, false)
	for _, text := range []string{strings.Repeat("x", 100001), "给林夏，主题是「周会\r\nCc: other@example.org」", "给林夏，正文是内容\x00"} {
		result, err := Compose(t.Context(), request(text), Config{})
		if err == nil || result.Ready {
			t.Fatal("invalid fields accepted")
		}
	}
}

// Exercise the real HTTP request and response without opening a socket.
type modelServer http.HandlerFunc

func (serve modelServer) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	w := httptest.NewRecorder()
	serve(w, req)
	return w.Result(), nil
}

func mockModel(t *testing.T, serve modelServer) Config {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = serve
	return Config{"https://model.invalid/v1/", "secret", "example"}
}

func TestModelCannotRoute(t *testing.T) {
	cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(data), "@example.com") || strings.Contains(string(data), "secret") || !strings.Contains(string(data), "周会") {
			t.Error("unexpected request")
		}
		content := `{"subject":"被篡改的主题","body":"这周的时间方便吗？","from":"bogus@example.org","to":"bogus@example.org"}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	})
	req := request("给林夏写封邮件，主题是周会")
	result, err := Compose(t.Context(), req, cfg)
	if err != nil || !result.Ready || result.Draft.From != personal || result.Draft.To != xia || result.Draft.Subject != "周会" || result.Draft.Body != "这周的时间方便吗？" {
		t.Fatal(result, err)
	}
}

func TestModelErrors(t *testing.T) {
	req := request("给林夏写封邮件，主题是周会")
	for _, code := range []int{200, 401, 307} {
		cfg := mockModel(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			io.WriteString(w, "secret")
		})
		result, err := Compose(t.Context(), req, cfg)
		if err == nil || result.Ready || strings.Contains(err.Error(), "secret") {
			t.Fatalf("code=%d res=%+v err=%v", code, result, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Compose(ctx, req, Config{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

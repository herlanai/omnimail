package mailbox

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestFolderDetection(t *testing.T) {
	rows := []*imap.ListData{
		{Mailbox: "Drafts", Attrs: []imap.MailboxAttr{imap.MailboxAttrNoSelect, imap.MailboxAttrDrafts}},
		{Mailbox: "INBOX.草稿箱", Delim: '.'},
		{Mailbox: "[Gmail]/Entwürfe", Delim: '/', Attrs: []imap.MailboxAttr{imap.MailboxAttrDrafts}},
	}
	if got := detectFolder(rows, roles["drafts"]); got != rows[2].Mailbox {
		t.Fatal(got)
	}
	if got := detectFolder(rows[:2], roles["drafts"]); got != rows[1].Mailbox {
		t.Fatal(got)
	}
	if got := detectFolder(rows, roles["sent"]); got != "" {
		t.Fatal(got)
	}
}

func TestInvalidHeaders(t *testing.T) {
	for _, m := range []Message{
		{From: "a@example.com", Subject: "normal\r\nCc: injected@example.com"},
		{From: "a@example.com", To: "b@example.com\nBcc: injected@example.com"},
		{From: "a@example.com", To: "not an address"},
		{From: "invalid"},
	} {
		if _, err := encodeDraft(m, "id@example.com"); err == nil {
			t.Fatal("invalid header accepted")
		}
	}
}

func TestPlainBody(t *testing.T) {
	raw := "Content-Type: multipart/mixed; boundary=part\r\n\r\n" +
		"--part\r\nContent-Type: text/plain\r\nContent-Disposition: attachment\r\n\r\nattachment\r\n" +
		"--part\r\nContent-Type: text/html\r\n\r\n<p>hello</p>\r\n" +
		"--part\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n你好，世界\r\n--part--\r\n"
	if got := parsePreview([]byte(raw)).Body; got != "你好，世界" {
		t.Fatal(got)
	}
	rich := "Content-Type: text/html; charset=utf-8\r\n\r\n<head><style>body{}</style></head><p>A &amp; B<br>你好</p><script>ignored</script><img src='https://example.com'>"
	if got := parsePreview([]byte(rich)).Body; got != "A & B\n你好" {
		t.Fatal(got)
	}
}

type fixtureSession struct {
	imapserver.Session
	reject  bool
	uidPlus bool
	observe func(imap.NumSet, *imap.FetchOptions)
}

func (s fixtureSession) Fetch(w *imapserver.FetchWriter, ids imap.NumSet, options *imap.FetchOptions) error {
	if s.observe != nil {
		s.observe(ids, options)
	}
	return s.Session.Fetch(w, ids, options)
}

func (s fixtureSession) Move(w *imapserver.MoveWriter, ids imap.NumSet, destination string) error {
	if _, ok := ids.(imap.UIDSet); !ok {
		return errors.New("expected UID MOVE")
	}
	return s.Session.(imapserver.SessionMove).Move(w, ids, destination)
}

func (s fixtureSession) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	if uids == nil {
		return errors.New("mailbox-wide expunge is forbidden")
	}
	return s.Session.Expunge(w, uids)
}

func (s fixtureSession) Append(box string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	if s.reject {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "sensitive text from server"}
	}
	data, err := s.Session.Append(box, r, options)
	if !s.uidPlus {
		data = nil
	}
	return data, err
}

// Exercise the wire protocol against an ephemeral TLS mail server. No actual
// account, external network, or system trust store modification is involved.
func testServer(t *testing.T, uidPlus bool) (Account, *imapmemserver.User, func()) {
	t.Helper()
	return testServerWithMove(t, uidPlus, false)
}

func testServerWithMove(t *testing.T, uidPlus, move bool) (Account, *imapmemserver.User, func()) {
	t.Helper()
	return testIMAP(t, uidPlus, move, false, nil)
}

func testIMAP(t *testing.T, uidPlus, move, startTLS bool, observe func(imap.NumSet, *imap.FetchOptions)) (Account, *imapmemserver.User, func()) {
	t.Helper()
	certs := httptest.NewTLSServer(nil)
	cert := certs.TLS.Certificates[0]
	roots := x509.NewCertPool()
	roots.AddCert(certs.Certificate())
	certs.Close()
	config := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if !startTLS {
		ln = tls.NewListener(ln, config)
	}
	a := Account{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Email: "sender@example.org", Username: "test", Password: "unit-test-password", roots: roots, IncomingStartTLS: startTLS}
	store := imapmemserver.New()
	u := imapmemserver.NewUser(a.Username, a.Password)
	store.AddUser(u)
	for _, name := range []string{"INBOX", "草稿箱", "Sent", "Trash", "垃圾邮件"} {
		if err := u.Create(name, nil); err != nil {
			t.Fatal(err)
		}
	}
	caps := imap.CapSet{imap.CapIMAP4rev1: {}}
	if uidPlus {
		caps[imap.CapUIDPlus] = struct{}{}
	}
	if move {
		caps[imap.CapMove] = struct{}{}
	}
	reject := make(chan struct{})
	server := imapserver.New(&imapserver.Options{Caps: caps, TLSConfig: config, NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
		s := fixtureSession{Session: store.NewSession(), uidPlus: uidPlus, observe: observe}
		select {
		case <-reject:
			s.reject = true
		default:
		}
		return s, nil, nil
	}})
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	t.Cleanup(func() {
		server.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return a, u, func() { close(reject) }
}

func TestIMAPStartTLS(t *testing.T) {
	ctx := t.Context()
	a, _, _ := testIMAP(t, true, false, true, nil)
	a.Protocol = "imap"
	if err := Verify(ctx, a); err != nil {
		t.Fatal(err)
	}
	m, err := SaveDraft(ctx, a, Message{Subject: "test", Body: "STARTTLS"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Read(ctx, a, "drafts", m.ID); err != nil || got.Body != m.Body {
		t.Fatalf("unable to read STARTTLS draft: %v", err)
	}
	a.roots = x509.NewCertPool()
	if err := Verify(ctx, a); !errors.Is(err, errUnavailable) {
		t.Fatalf("untrusted STARTTLS certificate: %v", err)
	}
}

func TestTLSRoundTrip(t *testing.T) {
	a, _, reject := testServer(t, true)
	ctx := t.Context()
	if err := Verify(ctx, a); err != nil {
		t.Fatal(err)
	}
	m := Message{To: "chen@example.org", Subject: "项目进展 · 第二期", Body: "陈老师，您好！\n\n下周二可以开会吗？"}
	first, err := SaveDraft(ctx, a, m)
	if err != nil || first.Warning != "" || first.ID == "" {
		t.Fatalf("saved=%+v, err=%v", first, err)
	}
	list, err := List(ctx, a, "drafts", 10)
	if err != nil || len(list) != 1 || list[0].ID != first.ID || list[0].Unread || list[0].Preview != "陈老师，您好！ 下周二可以开会吗？" || list[0].Body != "" {
		t.Fatalf("list=%+v, err=%v", list, err)
	}
	read, err := Read(ctx, a, "drafts", first.ID)
	if err != nil || read.From != a.Email || read.To != m.To || read.Subject != m.Subject || read.Body != m.Body {
		t.Fatalf("read=%+v, err=%v", read, err)
	}
	other := a
	other.Email = "other@example.org"
	if _, err := Read(ctx, other, "drafts", first.ID); !errors.Is(err, errStale) {
		t.Fatalf("wrong account: %v", err)
	}
	read.Body = "改成周三吧。"
	updated, err := SaveDraft(ctx, a, read)
	if err != nil || updated.Warning != "" || updated.ID == first.ID {
		t.Fatalf("update=%+v, err=%v", updated, err)
	}
	list, err = List(ctx, a, "drafts", 10)
	if err != nil || len(list) != 1 || list[0].ID != updated.ID || list[0].Preview != read.Body {
		t.Fatalf("list=%+v, err=%v", list, err)
	}
	if _, err = SaveDraft(ctx, a, first); !errors.Is(err, errStale) {
		t.Fatalf("stale edit: %v", err)
	}
	reject()
	if _, err = SaveDraft(ctx, a, updated); !errors.Is(err, errAppend) {
		t.Fatalf("rejected append: %v", err)
	}
	if after, err := Read(ctx, a, "drafts", updated.ID); err != nil || after.Body != updated.Body {
		t.Fatalf("lost last draft: %+v, err=%v", after, err)
	}
}

func TestSafeFallbackAndUnread(t *testing.T) {
	a, user, _ := testServer(t, false)
	ctx := t.Context()
	saved, err := SaveDraft(ctx, a, Message{Subject: "暂未决定收件人", Body: "待修改"})
	if err != nil || saved.Warning != "" || !strings.HasPrefix(saved.ID, "imap-") {
		t.Fatalf("message-id lookup: %+v, err=%v", saved, err)
	}
	saved.Body = "修改后"
	edit, err := SaveDraft(ctx, a, saved)
	if err != nil || edit.Warning == "" {
		t.Fatalf("edit=%+v, err=%v", edit, err)
	}
	if rows, err := List(ctx, a, "drafts", 30); err != nil || len(rows) != 2 || rows[0].Preview != edit.Body {
		t.Fatalf("old copy not kept: %+v, err=%v", rows, err)
	}
	body := strings.NewReader("From: Sender <from@example.org>\r\nSubject: Test\r\n\r\nHello")
	if _, err := user.Append("INBOX", body, &imap.AppendOptions{Time: time.Now(), Flags: []imap.Flag{imap.FlagFlagged}}); err != nil {
		t.Fatal(err)
	}
	starred, err := List(ctx, a, "starred", 10)
	if err != nil || len(starred) != 1 || !starred[0].Starred || !starred[0].Unread || starred[0].FromName != "Sender" {
		t.Fatalf("starred=%+v, err=%v", starred, err)
	}
	if _, err = Read(ctx, a, "starred", starred[0].ID); err != nil {
		t.Fatal(err)
	}
	if rows, err := List(ctx, a, "inbox", 1); err != nil || len(rows) != 1 || !rows[0].Unread {
		t.Fatalf("unexpected Seen change: %+v, err=%v", rows, err)
	}
}

func TestTLSAndCredentialProtection(t *testing.T) {
	a, _, _ := testServer(t, true)
	raw, _ := json.Marshal(a)
	if strings.Contains(string(raw), a.Password) {
		t.Fatal("password appeared in JSON")
	}
	invalid := a
	invalid.roots = x509.NewCertPool()
	if err := Verify(t.Context(), invalid); !errors.Is(err, errUnavailable) {
		t.Fatalf("untrusted certificate: %v", err)
	}
	a.Password = "wrong-password"
	if err := Verify(t.Context(), a); err == nil || strings.Contains(err.Error(), a.Password) {
		t.Fatalf("unexpected authentication result %v", err)
	}
}

func TestPreserveForeignDraft(t *testing.T) {
	a, user, _ := testServer(t, true)
	ctx := t.Context()
	body := strings.NewReader("From: sender@example.org\r\nMessage-ID: <other-client@example.org>\r\nSubject: Test\r\n\r\nOriginal")
	if _, err := user.Append("草稿箱", body, &imap.AppendOptions{Time: time.Now(), Flags: []imap.Flag{imap.FlagDraft}}); err != nil {
		t.Fatal(err)
	}
	rows, err := List(ctx, a, "drafts", 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("list=%+v, err=%v", rows, err)
	}
	old := rows[0]
	edit, err := SaveDraft(ctx, a, Message{ID: old.ID, Subject: old.Subject, Body: "New version"})
	if err != nil || edit.Warning == "" || edit.ID == old.ID {
		t.Fatalf("foreign draft was not saved as a copy: %+v, err=%v", edit, err)
	}
	if m, err := Read(ctx, a, "drafts", old.ID); err != nil || m.Body != "Original" {
		t.Fatalf("lost foreign draft: %+v, err=%v", m, err)
	}
}

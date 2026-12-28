package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/googlemail"
	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/zalando/go-keyring"
)

// The keyring mock is process-wide. Keep these tests sequential and leave a
// fresh in-memory provider installed, including after an assertion fails.
func letterDemo(t *testing.T) *Service {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	return openDemo(t, t.TempDir())
}

func sampleLetter() Letter {
	return Letter{
		From: personal, To: "xia@example.com", Cc: "ran@example.com", Bcc: "zhou@example.com",
		Subject: "项目会议", Body: "周三见。", Markdown: "**周三**见。", HTML: "<strong>周三</strong>见。",
		Attachments: []mailbox.Attachment{{Name: "议程.txt", Data: "YWJj"}},
	}
}

func readLocal(t *testing.T, s *Service, owner, folder, id string) mailbox.Message {
	t.Helper()
	r := s.Read(t.Context(), MailQuery{Email: owner, Folder: folder, ID: id})
	if r.Error != "" || len(r.Messages) != 1 || r.Messages[0].Folder != folder ||
		r.Messages[0].ID != id || r.Messages[0].From != owner {
		t.Fatalf("missing %s item %q for %s: %s", folder, id, owner, r.Error)
	}
	return r.Messages[0]
}

func TestLetterManualLifecycle(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	for _, account := range s.State(ctx, struct{}{}).Accounts {
		if !account.Local {
			t.Fatal("this test must use demo accounts only")
		}
	}
	homeDrafts, workDrafts := draftCount(t, s, personal), draftCount(t, s, work)
	l := sampleLetter()
	l.To = "" // A draft can be started before the recipient is known.
	first := s.Compose(ctx, WriteInput{Letter: &l})
	if first.Error != "" || first.ID == "" {
		t.Fatal(first)
	}
	l.ID, l.To, l.Subject = first.ID, "xia@example.com", "  新的会议安排  "
	if r := s.Compose(ctx, WriteInput{Letter: &l}); r.Error != "" || r.ID != first.ID {
		t.Fatal(r)
	}
	if draftCount(t, s, personal) != homeDrafts+1 {
		t.Fatal("edit duplicated the draft")
	}

	// Switching accounts cannot move an existing draft under another owner.
	l.From = work
	if r := s.Compose(ctx, WriteInput{Letter: &l}); r.Error == "" {
		t.Fatal("accepted another account’s draft ID")
	}
	l.ID = ""
	second := s.Compose(ctx, WriteInput{Letter: &l})
	if second.Error != "" || second.ID == "" || second.ID == first.ID {
		t.Fatal(second)
	}
	s = openDemo(t, s.dir)
	if s.State(ctx, struct{}{}).Prefs.Email != work || draftCount(t, s, work) != workDrafts+1 {
		t.Fatal("sender did not persist")
	}
	l.ID = second.ID
	sentCount := func() int { return len(s.List(ctx, MailQuery{Email: work, Folder: "sent"}).Messages) }
	before := sentCount()
	if r := s.Send(ctx, WriteInput{Letter: &l}); r.Error == "" || sentCount() != before || draftCount(t, s, work) != workDrafts+1 {
		t.Fatal("unconfirmed submission changed mailboxes")
	}
	sent := s.Send(ctx, WriteInput{Letter: &l, Confirm: true})
	if sent.Error != "" || sent.ID == "" || sent.ID == second.ID || sentCount() != before+1 || draftCount(t, s, work) != workDrafts {
		t.Fatal(sent)
	}
	if r := s.Send(ctx, WriteInput{Letter: &l, Confirm: true}); r.Error == "" || sentCount() != before+1 {
		t.Fatal("stale draft sent twice")
	}
	s = openDemo(t, s.dir)
	for _, m := range []mailbox.Message{readLocal(t, s, personal, "drafts", first.ID), readLocal(t, s, work, "sent", sent.ID)} {
		if m.Subject != "新的会议安排" || m.To != l.To || m.Cc != l.Cc || m.Bcc != l.Bcc ||
			m.Body != l.Body || m.Markdown != l.Markdown || m.HTML != "" || !slices.Equal(m.Attachments, l.Attachments) {
			t.Fatal("lost fields or exposed raw HTML")
		}
	}
}

func TestLetterManualEditDetachesConversation(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	c := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: personal, Text: "给林夏写封邮件，主题是设计反馈"}), personal)
	l := sampleLetter()
	l.ID = c.MessageID
	if out := s.Compose(ctx, WriteInput{Letter: &l}); out.Error != "" || out.ID != l.ID {
		t.Fatal(out)
	}
	s = openDemo(t, s.dir)
	chat := s.OpenChat(ctx, ChatID{ID: c.ID})
	if chat.Chat == nil || chat.Chat.Saved || chat.Chat.MessageID != "" {
		t.Fatal("conversation still points to the hand-edited draft")
	}
	if stale := s.Save(ctx, SaveInput{ID: c.ID, MessageID: c.MessageID, Draft: *c.Draft}); stale.Error == "" {
		t.Fatal("stale chat was allowed to overwrite the manual edit")
	}
	next := checkSaved(t, s, s.Chat(ctx, ChatInput{ID: c.ID, Email: personal, Text: "加一句周五前请回复"}), personal)
	if next.MessageID == l.ID {
		t.Fatal("chat reused a hand-edited draft")
	}
	m := readLocal(t, s, personal, "drafts", l.ID)
	if m.Body != l.Body || m.Markdown != l.Markdown || m.Bcc != l.Bcc || !slices.Equal(m.Attachments, l.Attachments) {
		t.Fatal("chat changed the hand-edited draft")
	}
}

func TestLetterValidation(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	before := draftCount(t, s, personal)
	for name, change := range map[string]func(*Letter){
		"unknown owner":   func(l *Letter) { l.From = "missing@example.invalid" },
		"invalid address": func(l *Letter) { l.Cc = "not an address" },
		"bcc injection":   func(l *Letter) { l.Bcc += "\r\nTo: other@example.com" },
		"long body":       func(l *Letter) { l.Body = strings.Repeat("x", (256<<10)+1) },
		"long markdown":   func(l *Letter) { l.Markdown = strings.Repeat("x", (2<<20)+1) },
		"long html":       func(l *Letter) { l.HTML = strings.Repeat("x", (2<<20)+1) },
		"bad filename":    func(l *Letter) { l.Attachments[0].Name = "../file.txt" },
		"invalid base64":  func(l *Letter) { l.Attachments[0].Data = "?!" },
		"too many files":  func(l *Letter) { l.Attachments = slices.Repeat(l.Attachments, 21) },
		"over attachment quota": func(l *Letter) {
			l.Attachments = append(l.Attachments, mailbox.Attachment{Name: "large.bin", Data: base64.StdEncoding.EncodeToString(make([]byte, 5<<20))})
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := sampleLetter()
			change(&l)
			if r := s.Compose(ctx, WriteInput{Letter: &l}); r.Error == "" || r.ID != "" {
				t.Fatal("invalid draft accepted")
			}
		})
	}
	for _, l := range []Letter{{From: personal, Subject: "No recipient"}, {From: personal, To: "xia@example.com", Body: "No subject"}} {
		if r := s.Send(ctx, WriteInput{Letter: &l, Confirm: true}); r.Error == "" {
			t.Fatal("submitted incomplete email")
		}
	}
	if draftCount(t, s, personal) != before {
		t.Fatal("validation failures created drafts")
	}
}

func TestLetterChunkedAttachmentRoundTrip(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	l := sampleLetter()
	l.Attachments = []mailbox.Attachment{{Name: "图稿.bin", Data: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0, 1, 254, 255}, (5<<20)/4))}}
	raw, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	var key string
	for offset := 0; offset < len(raw); offset += 42 << 10 {
		data := raw[offset:min(offset+(42<<10), len(raw))]
		p := s.Upload(ctx, Part{Key: key, Offset: offset, Data: base64.StdEncoding.EncodeToString(data)})
		if p.Error != "" || p.Key == "" || key != "" && key != p.Key {
			t.Fatalf("chunk at %d: %s", offset, p.Error)
		}
		key = p.Key
	}
	if r := s.Send(ctx, WriteInput{Upload: key}); r.Error == "" {
		t.Fatal("missing send confirmation")
	}
	r := s.Compose(ctx, WriteInput{Upload: key})
	if r.Error != "" || r.ID == "" {
		t.Fatal(r)
	}
	if retry := s.Compose(ctx, WriteInput{Upload: key}); retry.Error != transferError {
		t.Fatal("upload token reused")
	}
	s = openDemo(t, s.dir)
	list := s.List(ctx, MailQuery{Email: personal, Folder: "drafts"})
	if len(list.Messages) == 0 || list.Messages[0].ID != r.ID {
		t.Fatal("uploaded draft missing from list")
	}
	summary := list.Messages[0]
	if summary.Attachments != nil || summary.Body != "" || summary.HTML != "" || summary.Markdown != "" {
		t.Fatal("large payload leaked into list")
	}
	res := s.Read(ctx, MailQuery{Email: personal, Folder: "drafts", ID: r.ID})
	if res.Download == "" || len(res.Messages) != 0 {
		t.Fatal("expected a download token")
	}
	key = res.Download
	if s.Download(ctx, Part{Key: key, Offset: -1}).Error == "" ||
		s.Download(ctx, Part{Key: key, Offset: maxTransfer}).Error == "" ||
		s.Upload(ctx, Part{Key: key, Data: "YQ=="}).Error == "" {
		t.Fatal("download accepted invalid access")
	}
	var buf bytes.Buffer
	for {
		part := s.Download(ctx, Part{Key: key, Offset: buf.Len()})
		data, err := base64.StdEncoding.DecodeString(part.Data)
		if part.Error != "" || part.Key != key || err != nil || len(data) == 0 || len(data) > 512<<10 || buf.Len()+len(data) > maxTransfer {
			t.Fatalf("bad download chunk at %d", buf.Len())
		}
		buf.Write(data)
		if part.Done {
			break
		}
	}
	if s.Download(ctx, Part{Key: key}).Error == "" {
		t.Fatal("download survived its final chunk")
	}
	var m mailbox.Message
	if json.Unmarshal(buf.Bytes(), &m) != nil || m.HTML != "" || m.Markdown != l.Markdown || !slices.Equal(l.Attachments, m.Attachments) {
		t.Fatal("large attachment failed to round trip")
	}
}

func TestLetterTransferLimits(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	if r := s.details(mailbox.Message{Body: strings.Repeat("x", maxTransfer)}); r.Error == "" || r.Error == transferError {
		t.Fatal("oversized download was not rejected by the size check")
	}
	for _, p := range []Part{
		{}, {Data: "?"}, {Offset: 1, Data: "YQ=="}, {Key: "missing", Data: "YQ=="},
		{Data: base64.StdEncoding.EncodeToString(make([]byte, (42<<10)+1))},
	} {
		if r := s.Upload(ctx, p); r.Error != transferError {
			t.Fatal("invalid upload accepted")
		}
	}
	start := Part{Data: "YQ=="}
	first := s.Upload(ctx, start)
	if first.Error != "" || s.Upload(ctx, Part{Key: first.Key, Data: "YQ=="}).Error == "" || s.Download(ctx, Part{Key: first.Key}).Error == "" {
		t.Fatal("upload offset or direction not enforced")
	}
	for range 3 {
		if s.Upload(ctx, start).Error != "" {
			t.Fatal("could not fill four transfer slots")
		}
	}
	if s.Upload(ctx, start).Error == "" {
		t.Fatal("allowed a fifth active transfer")
	}
	s.transfers.Lock()
	f := s.transfers.items[first.Key]
	f.expires = time.Now().Add(-time.Second)
	s.transfers.Unlock()
	if s.Upload(ctx, Part{Key: first.Key, Offset: 1, Data: "YQ=="}).Error == "" || s.Compose(ctx, WriteInput{Upload: first.Key}).Error != transferError {
		t.Fatal("expired token accepted")
	}
}

func checkNoSecrets(t *testing.T, s *Service, secrets ...string) {
	t.Helper()
	state, err := json.Marshal(s.State(t.Context(), struct{}{}))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(s.dir, "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if bytes.Contains(state, []byte(secret)) || bytes.Contains(file, []byte(secret)) {
			t.Fatal("secret exposed in public snapshot or workspace")
		}
	}
}

func TestLetterCredentialRotationAndHostChanges(t *testing.T) {
	s := letterDemo(t)
	a := mailbox.Account{Email: "sender@example.invalid", Host: "imap.example.invalid", Port: 993, SMTPHost: "smtp.example.invalid", SMTPPort: 465}
	secret := accountSecret{Password: "test-inbound-secret", SMTPPassword: "test-outbound-secret"}
	if r := s.storeAccount(a, "Test", secret); r.Error != "" {
		t.Fatal(r.Error)
	}
	s = openDemo(t, s.dir)
	checkNoSecrets(t, s, secret.Password, secret.SMTPPassword)
	d := s.read()
	creds, err := s.credentials(t.Context(), d, a.Email)
	if err != nil || creds.Password != secret.Password || creds.SMTPPassword != secret.SMTPPassword {
		t.Fatal("mock credentials failed to load")
	}

	// Changed endpoints must be rejected before verification. A canceled
	// context also prevents any connection if that validation regresses.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, change := range []func(*mailbox.Account){
		func(a *mailbox.Account) { a.Host = "other.invalid" },
		func(a *mailbox.Account) { a.Port++ },
		func(a *mailbox.Account) { a.Username = "other" },
		func(a *mailbox.Account) { a.SMTPHost = "other.invalid" },
		func(a *mailbox.Account) { a.SMTPPort++ },
		func(a *mailbox.Account) { a.SMTPUsername = "other" },
		func(a *mailbox.Account) { a.StartTLS = true },
	} {
		edit := a
		change(&edit)
		input := ConnectInput{Server: edit, Edit: true}
		const freshPassword = "修改服务器后请重新填写授权码"
		if s.TestAccount(ctx, input).Error != freshPassword || s.Connect(ctx, input).Error != freshPassword {
			t.Fatal("credential reuse across endpoint changes")
		}
	}
	if s.read().Servers[a.Email] != a {
		t.Fatal("rejected edit persisted")
	}
	secret.Password = "test-rotated-secret"
	if r := s.storeAccount(a, "Updated", secret); r.Error != "" {
		t.Fatal(r.Error)
	}
	if _, err := s.credentials(t.Context(), d, a.Email); err == nil {
		t.Fatal("stale account snapshot read a new secret")
	}
	if _, err := keyring.Get(s.vault(), d.secretID(a.Email)); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("old key was not removed")
	}
	key := s.read().secretID(a.Email)
	checkNoSecrets(t, s, secret.Password, secret.SMTPPassword)
	if r := s.Disconnect(t.Context(), RemoveInput{Email: a.Email}); r.Error != "" {
		t.Fatal(r.Error)
	}
	if _, err := keyring.Get(s.vault(), key); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("disconnect left credentials behind")
	}
	if _, ok := s.read().account(a.Email); ok || s.read().Prefs.Email == a.Email {
		t.Fatal("disconnected account still active")
	}
}

func TestLetterGoogleConfigurationPrivacy(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	client := googlemail.Client{ClientID: "omnimail-test.apps.googleusercontent.com", ClientSecret: "test-client-secret"}
	if s.ConfigureGoogle(ctx, googlemail.Client{ClientID: client.ClientID}).Error == "" {
		t.Fatal("accepted missing initial secret")
	}
	if r := s.ConfigureGoogle(ctx, client); r.Error != "" {
		t.Fatal(r.Error)
	}
	if r := s.ConfigureGoogle(ctx, googlemail.Client{ClientID: client.ClientID}); r.Error != "" {
		t.Fatal("could not reuse stored client secret")
	}
	token := googlemail.Token{Email: "google@example.invalid", AccessToken: "test-access-token", RefreshToken: "test-refresh-token", Expiry: time.Now().Add(time.Hour)}
	a := mailbox.Account{Email: token.Email, Host: "imap.example.invalid", SMTPHost: "smtp.example.invalid", OAuthToken: token.AccessToken}
	if r := s.storeAccount(a, "Google test", accountSecret{Token: &token}); r.Error != "" {
		t.Fatal(r.Error)
	}
	s = openDemo(t, s.dir)
	d := s.read()
	stored, err := s.googleClient(d)
	if err != nil || stored != client || d.Servers[a.Email].OAuthToken != "" {
		t.Fatal("OAuth configuration restoration failed")
	}
	secret, err := s.secret(d, a.Email)
	if err != nil || secret.Token == nil || secret.Token.AccessToken != token.AccessToken || secret.Token.RefreshToken != token.RefreshToken {
		t.Fatal("mock token persistence failed")
	}
	checkNoSecrets(t, s, client.ClientSecret, token.AccessToken, token.RefreshToken)
	next := googlemail.Client{ClientID: "omnimail-next.apps.googleusercontent.com", ClientSecret: "test-next-client-secret"}
	if s.ConfigureGoogle(ctx, next).Error == "" {
		t.Fatal("allowed OAuth client change with connected account")
	}
	if r := s.Disconnect(ctx, RemoveInput{Email: a.Email, Revoke: false}); r.Error != "" {
		t.Fatal(r.Error)
	}
	if r := s.ConfigureGoogle(ctx, next); r.Error != "" {
		t.Fatal(r.Error)
	}
	if _, err := keyring.Get(s.vault(), "google:"+client.ClientID); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("old client secret still available")
	}
	checkNoSecrets(t, s, next.ClientSecret)
	keyring.MockInitWithError(errors.New("sensitive test failure"))
	if status := s.ConfigureGoogle(ctx, client); status.Error != keyError {
		t.Fatal("did not sanitize keyring failure")
	}
	if s.read().GoogleClientID != next.ClientID {
		t.Fatal("keyring failure changed active Google client")
	}
}

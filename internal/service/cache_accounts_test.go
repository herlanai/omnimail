package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcache"
	"github.com/zalando/go-keyring"
)

func TestOneDatabasePerMailbox(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	ctx, dir := t.Context(), t.TempDir()
	root := filepath.Join(dir, "mail")
	const other = "offline@demo.invalid"
	// Recreate 0.2.8 directly. The first account is currently using IMAP
	// and also has an older POP database with downloaded mail and a draft.
	imap := mailbox.Account{Email: popAddress, Protocol: "imap", Host: "imap.demo.invalid", Port: 993}
	pop := mailbox.Account{Email: popAddress, Protocol: "pop3", Host: "pop.demo.invalid", Port: 995}
	d := store{
		Accounts: []Account{{Email: popAddress}, {Email: other}},
		Servers: map[string]mailbox.Account{
			popAddress: imap,
			other:      {Email: other, Protocol: "imap", Host: "offline.demo.invalid", Port: 993},
		},
		CacheIDs: map[string]string{popAddress: "first", other: "second"},
		Prefs:    Prefs{Email: popAddress, Glaze: "ivory"},
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspace.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	seed := func(owner string, messages ...mailbox.Message) string {
		t.Helper()
		db, err := mailcache.Open(root, owner)
		if err != nil {
			t.Fatal(err)
		}
		// Both protocol files originally used unprefixed row keys.
		if err := db.Apply(messages, nil); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		return mailcache.Path(root, owner)
	}
	first := imapFixture(popAddress, "imap-1-00000000000000000000000000000001")
	second := imapFixture(other, first.ID) // Same key, different owner and payload.
	second.Subject, second.Body = "Offline", "Other account only"
	second.Attachments = []mailbox.Attachment{{Name: "offline.txt", Data: "ZA=="}}
	download := popLetter(3)
	download.Full, download.Starred = true, true
	draft := mailbox.Message{
		ID: "draft-local", Folder: "drafts", From: popAddress, Subject: "Not sent", Full: true,
		Body: "Draft text", Markdown: "**Draft** text", HTML: "<b>Draft</b> text",
		Attachments: []mailbox.Attachment{{Name: "draft.txt", Data: "AAEC"}},
	}
	a := seed(d.owner(popAddress, "imap"), first)
	b := seed(d.owner(other, "imap"), second)
	old := seed(d.owner(popAddress, "pop3"), download, draft)
	files := func(want ...string) {
		t.Helper()
		got, err := filepath.Glob(filepath.Join(root, "*.sqlite"))
		slices.Sort(want)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("database files %v, want %v: %v", got, want, err)
		}
	}
	files(a, b, old)
	s := openDemo(t, dir)
	files(a, b)
	check := func(email string, m mailbox.Message) {
		t.Helper()
		q := MailQuery{Email: email, Folder: m.Folder, ID: m.ID, Cached: true}
		list := s.List(ctx, q)
		if list.Error != "" || list.Warning != "" || len(list.Messages) != 1 ||
			list.Messages[0].ID != m.ID || list.Messages[0].Subject != m.Subject {
			t.Fatalf("%s %s: wrong cached list %+v", email, m.Folder, list)
		}
		got, err := s.cachedMessage(s.read(), email, m.ID)
		if err != nil || !got.Full || got.To != m.To || got.From != m.From || got.Body != m.Body ||
			got.Markdown != m.Markdown || got.HTML != m.HTML || got.RichBody != m.RichBody ||
			got.Starred != m.Starred || got.Unread != m.Unread || !slices.Equal(got.Attachments, m.Attachments) {
			t.Fatalf("%s lost or mixed payload for %s: %+v, %v", email, m.ID, got, err)
		}
	}
	edit := func(server mailbox.Account) {
		t.Helper()
		in := ConnectInput{Server: server, Edit: true, SkipTest: true, Password: "fixture-password"}
		if res := s.Connect(ctx, in); res.Error != "" {
			t.Fatal(res.Error)
		}
		files(a, b)
		check(other, second)
	}
	check(popAddress, first)
	check(other, second)
	// The other account has no credentials. An attempted refresh must
	// fall back to that account's own database, without contacting a server.
	if out := s.List(ctx, MailQuery{Email: other, Folder: "inbox"}); out.Error != "" ||
		out.Warning != imapOffline || len(out.Messages) != 1 || out.Messages[0].To != other {
		t.Fatalf("offline fallback failed: %+v", out)
	}
	for range 2 {
		edit(pop)
		check(popAddress, download)
		check(popAddress, draft)
		s = openDemo(t, dir)
		check(popAddress, download)
		check(popAddress, draft)
		edit(imap)
		s = openDemo(t, dir)
		for _, row := range s.read().Messages[popAddress] {
			if row.ID == draft.ID || row.ID == download.ID {
				t.Fatal("POP content visible in IMAP")
			}
		}
	}
	if res := s.Disconnect(ctx, RemoveInput{Email: popAddress}); res.Error != "" {
		t.Fatal(res.Error)
	}
	s = openDemo(t, dir)
	files(b)
	check(other, second)
}

func TestDamagedPOPDatabaseLeavesOtherMailboxReadable(t *testing.T) {
	s := popService(t)
	const other = "unaffected@demo.invalid"
	addIMAPFixture(t, s, other, "offline.demo.invalid")
	m := imapFixture(other, "still-available")
	if err := s.changeMail(other, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	legacy := mailcache.Path(s.mailRoot(), s.read().owner(popAddress, "pop3"))
	const damaged = "damaged SQLite database"
	if err := os.WriteFile(legacy, []byte(damaged), 0600); err != nil {
		t.Fatal(err)
	}
	s = openDemo(t, s.dir)
	if got := s.List(t.Context(), MailQuery{Email: popAddress, Folder: "inbox", Cached: true}); got.Error != cacheError {
		t.Fatalf("damaged database silently accepted: %+v", got)
	}
	if raw, err := os.ReadFile(legacy); err != nil || string(raw) != damaged {
		t.Fatalf("failed migration modified the original: %v", err)
	}
	q := MailQuery{Email: other, Folder: "inbox", ID: m.ID}
	if got := s.Read(t.Context(), q); got.Error != "" || len(got.Messages) != 1 || got.Messages[0].Body != m.Body {
		t.Fatalf("unaffected mailbox unavailable: %+v", got)
	}
}

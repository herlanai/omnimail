package service

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestSystemAccountMigration(t *testing.T) {
	dir := t.TempDir()
	history := filepath.Join(dir, "workspace.json")
	system := filepath.Join(dir, "system.sqlite")
	server := mailbox.Account{Email: popAddress, Protocol: "pop3", Host: "pop.demo.invalid", Port: 995}
	chat := Chat{Email: popAddress, ID: "old-chat", Draft: &compose.Draft{Body: "assistant draft text"}}
	letter := mailbox.Message{ID: "local-draft", Folder: "drafts", From: popAddress, Body: "private message text",
		Attachments: []mailbox.Attachment{{Name: "private-document.txt", Data: "YWJj"}}}
	raw, err := json.Marshal(map[string]any{
		"Accounts": []Account{{Email: popAddress, Name: "Reader"}},
		"Servers":  map[string]mailbox.Account{popAddress: server},
		"Secrets":  map[string]string{popAddress: "mail:reference"},
		"CacheIDs": map[string]string{popAddress: "cache-reference"},
		"Chats":    []Chat{chat},
		"Prefs":    Prefs{Email: popAddress, Glaze: "mist"},
		"Messages": map[string][]mailbox.Message{popAddress: {letter}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(history, raw, 0600); err != nil {
		t.Fatal(err)
	}
	// Fail after mail import but before the account database can be published.
	if err := os.Mkdir(system, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir, false); err == nil {
		t.Fatal("accepted a directory as the account database")
	}
	if after, err := os.ReadFile(history); err != nil || !bytes.Equal(raw, after) {
		t.Fatal("failed migration changed the old workspace")
	}
	if err := os.Remove(system); err != nil {
		t.Fatal(err)
	}
	openDemo(t, dir)
	s := openDemo(t, dir)
	d := s.read()
	if d.Servers[popAddress] != server || d.Secrets[popAddress] != "mail:reference" || d.CacheIDs[popAddress] != "cache-reference" ||
		d.Prefs.Glaze != "mist" || len(d.Chats) != 1 || d.Chats[0].Draft.Body != chat.Draft.Body {
		t.Fatal("lost account settings or conversation history")
	}
	if m, err := s.cachedMessage(d, popAddress, letter.ID); err != nil || m.Body != letter.Body || len(m.Attachments) != 1 {
		t.Fatal("lost the mailbox draft on migration retry")
	}
	if info, err := os.Stat(system); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("missing private system database")
	}
	checkAbsent := func(file string, fields ...string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fields {
			if bytes.Contains(b, []byte(f)) {
				t.Errorf("%s appeared in %s", f, filepath.Base(file))
			}
		}
	}
	checkAbsent(history, `"Accounts"`, `"Servers"`, `"Secrets"`, `"CacheIDs"`, `"Messages"`, server.Host, "mail:reference", "cache-reference")
	checkAbsent(system, chat.Draft.Body, letter.Body, letter.Attachments[0].Name)
}

func TestSystemAccountPublicationFailure(t *testing.T) {
	s := popService(t)
	server, before := s.read().Servers[popAddress], s.accountSet
	history := filepath.Join(s.dir, "workspace.json")
	if err := os.Rename(history, history+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(history, 0700); err != nil {
		t.Fatal(err)
	}
	if status := s.storeAccount(server, "New name", accountSecret{Password: "new-password"}); status.Error == "" {
		t.Fatal("published an account change without matching history")
	}
	if err := os.Remove(history); err != nil {
		t.Fatal(err)
	}
	// The database must still have just the original revision, recoverable
	// independently even when the history file is unavailable.
	s = openDemo(t, s.dir)
	credentials, err := s.credentials(t.Context(), s.read(), popAddress)
	if err != nil || s.accountSet != before || credentials.Password != "incoming-fixture" {
		t.Fatal("failed publication replaced the original account or Keychain reference")
	}
}

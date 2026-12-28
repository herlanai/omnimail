package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/zalando/go-keyring"
)

func TestLegacyMailMigration(t *testing.T) {
	// Write the pre-SQLite layout directly. Opening a current service first
	// would seed the database and could hide an incomplete migration.
	const owner = "migration@demo.invalid"
	for _, tc := range []struct{ name, broken string }{
		{"success", ""}, {"damaged payload", "{"}, {"mismatched ID", `{"id":"pop-foreign"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyring.MockInit()
			t.Cleanup(keyring.MockInit)
			dir := t.TempDir()
			workspace := filepath.Join(dir, "workspace.json")
			oldPOP := filepath.Join(dir, "pop", fmt.Sprintf("%x", sha256.Sum256([]byte(owner))))
			if err := os.MkdirAll(oldPOP, 0700); err != nil {
				t.Fatal(err)
			}
			payloadPath := func(id string) string {
				return filepath.Join(oldPOP, fmt.Sprintf("%x.json", sha256.Sum256([]byte(id))))
			}
			write := func(path string, data []byte) {
				t.Helper()
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			marshal := func(v any) []byte {
				t.Helper()
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			draft := mailbox.Message{ID: "draft", Folder: "drafts", From: personal, Body: "Local private draft", Markdown: "**private**"}
			first := mailbox.Message{ID: "pop-1", Folder: "inbox", To: owner, Unread: true, Body: "Downloaded body", Attachments: []mailbox.Attachment{{Name: "file.txt", Data: "YWJj"}}}
			second := mailbox.Message{ID: "pop-2", Folder: "inbox", To: owner, Body: "Another download"}
			// The JSON index carries current local flags, while the downloaded
			// file still has the original server values.
			changed := mailbox.Message{ID: first.ID, Folder: "trash", Starred: true}
			old := marshal(map[string]any{
				"Accounts": []Account{{Email: personal, Local: true}, {Email: owner}},
				"Servers":  map[string]mailbox.Account{owner: {Email: owner, Protocol: "pop3", Host: "pop.demo.invalid", Port: 995}},
				"Messages": map[string][]mailbox.Message{personal: {draft}, owner: {changed, {ID: second.ID, Folder: "inbox"}}},
				"Prefs":    Prefs{Email: owner, Glaze: "ivory"},
			})
			write(workspace, old)
			write(payloadPath(first.ID), marshal(first))
			if tc.broken != "" {
				write(payloadPath(second.ID), []byte(tc.broken))
				if _, err := New(dir, false); err == nil {
					t.Fatal("corrupt POP payload accepted")
				}
				if !bytes.Equal(read(workspace), old) || !bytes.Equal(read(payloadPath(first.ID)), marshal(first)) || string(read(payloadPath(second.ID))) != tc.broken {
					t.Fatal("failed migration altered the original files")
				}
			}
			write(payloadPath(second.ID), marshal(second))
			openDemo(t, dir)
			if _, err := os.Stat(oldPOP); !os.IsNotExist(err) {
				t.Fatal("legacy POP directory retained after successful migration")
			}
			if raw := read(workspace); bytes.Contains(raw, []byte(`"Messages"`)) || bytes.Contains(raw, []byte(draft.Body)) || bytes.Contains(raw, []byte(first.Body)) {
				t.Fatal("workspace still contains mail data")
			}
			// A retry after a partial import and a second launch must both
			// reuse the same IDs. Only SQLite remains at this point.
			s := openDemo(t, dir)
			d := s.read()
			if len(d.Messages[owner]) != 2 || len(d.Messages[personal]) != 1 {
				t.Fatal("migration lost or duplicated messages")
			}
			first.Folder, first.Starred, first.Unread = changed.Folder, changed.Starred, changed.Unread
			for _, want := range []mailbox.Message{draft, first, second} {
				email := owner
				if want.ID == draft.ID {
					email = personal
				}
				got, err := s.cachedMessage(d, email, want.ID)
				if err != nil || !got.Full || got.Body != want.Body || got.Markdown != want.Markdown || got.Folder != want.Folder ||
					got.Unread != want.Unread || got.Starred != want.Starred || !slices.Equal(got.Attachments, want.Attachments) {
					t.Fatalf("failed to restore %s: %v", want.ID, err)
				}
			}
		})
	}
}

func TestDemoStateHiddenUntilLastAccountRemoved(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	snapshot := func() Snapshot { return s.State(ctx, struct{}{}) }
	before := snapshot()
	if len(before.Accounts) == 0 || len(before.Chats) == 0 || len(before.Contacts) == 0 {
		t.Fatal("missing demo data")
	}
	check := func(count int, selected string) {
		t.Helper()
		state := snapshot()
		if len(state.Accounts) != count || state.Prefs.Email != selected || len(state.Chats) != 0 || len(state.Contacts) != 0 {
			t.Fatal("connected mailbox state exposed demos or selected a hidden sender")
		}
		for _, a := range state.Accounts {
			if a.Local || a.Server == nil {
				t.Fatal("demo account visible in connected mode")
			}
		}
	}
	const first, second = "first@demo.invalid", "second@demo.invalid"
	for i, email := range []string{first, second} {
		in := ConnectInput{Server: mailbox.Account{Email: email, Host: "imap.demo.invalid"}, Password: "fixture-password", SkipTest: true}
		if out := s.Connect(ctx, in); out.Error != "" {
			t.Fatal(out.Error)
		}
		check(i+1, email)
	}
	s = openDemo(t, s.dir)
	check(2, second)
	if res := s.Preferences(ctx, before.Prefs); res.Error == "" {
		t.Fatal("allowed selection of a hidden demo account")
	}
	if res := s.Disconnect(ctx, RemoveInput{Email: second}); res.Error != "" {
		t.Fatal(res.Error)
	}
	check(1, first)
	if res := s.Disconnect(ctx, RemoveInput{Email: first}); res.Error != "" {
		t.Fatal(res.Error)
	}
	s = openDemo(t, s.dir)
	if !reflect.DeepEqual(snapshot(), before) {
		t.Fatal("demo senders, counts, contacts or conversations not restored")
	}
}

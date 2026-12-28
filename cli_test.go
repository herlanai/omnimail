//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herlanai/omnigo/omniweb"
	"github.com/herlanai/omnimail/internal/mailcli"
	"github.com/herlanai/omnimail/internal/service"
)

func invokeCLI(t *testing.T, dir, stdin string, code int, status string, args ...string) mailcli.Result {
	t.Helper()
	var out bytes.Buffer
	exit := mailcli.Run(t.Context(), dir, args, strings.NewReader(stdin), &out)
	var r mailcli.Result
	if json.Unmarshal(out.Bytes(), &r) != nil || exit != code || r.OK != (code == 0) || r.Status != status {
		t.Fatalf("exit %d, output %s", exit, out.String())
	}
	for _, private := range []string{"private-preview", "blind@example.org", "smtpHost", "password", "attachments", "contacts"} {
		if strings.Contains(out.String(), private) {
			t.Fatal("CLI included private message or connection data")
		}
	}
	return r
}

func TestCLIWithDesktopAndOnDisk(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	const sender = "studio@example.com"
	const input = `{"from":"STUDIO@example.com","to":"one@example.org","bcc":"blind@example.org","subject":"Test","body":"private-preview"}`
	invokeCLI(t, dir, input, 2, "confirmation_required", "send", "--json")
	if _, err := os.Stat(filepath.Join(dir, "workspace.json")); !os.IsNotExist(err) {
		t.Fatal("unconfirmed send opened the workspace")
	}
	list := invokeCLI(t, dir, "", 0, "accounts", "accounts")
	if len(list.Accounts) != 2 || !list.Accounts[0].Demo || list.Accounts[0].CanSend {
		t.Fatal("demo accounts look deliverable")
	}
	session, err := mailcli.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	invokeCLI(t, dir, input, 1, "busy", "send", "--confirm", "--json")
	s, err := service.New(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	updates := make(chan outgoingUpdate, 4)
	b := bindings{outgoing: func(u outgoingUpdate) (omniweb.EventDelivery, error) {
		updates <- u
		return omniweb.EventDelivery{}, nil
	}}
	if err := session.Serve(ctx, b.cliHandler(s)); err != nil {
		t.Fatal(err)
	}
	before := s.State(ctx, struct{}{})
	invokeCLI(t, dir, input, 0, "validated", "send", "--json", "--dry-run")
	invokeCLI(t, dir, "", 1, "account_not_found", "send", "--from", "missing@example.org", "--confirm")
	invokeCLI(t, dir, "", 2, "invalid_input", "send", "--from", sender, "--to", "one@example.org", "--subject", "Hello\r\nBcc: x@example.org", "--confirm")
	if len(updates) > 0 || len(s.List(ctx, service.MailQuery{Email: sender, Folder: "sent"}).Messages) != 0 {
		t.Fatal("failed or preview commands changed mail")
	}

	draft := invokeCLI(t, dir, input, 0, "draft_saved", "draft", "--json")
	after := s.State(ctx, struct{}{})
	if draft.From != sender || !draft.Demo || after.Prefs != before.Prefs || after.Accounts[1].Drafts != before.Accounts[1].Drafts+1 {
		t.Fatal("CLI draft wrote to the wrong account or changed window preferences")
	}
	sent := invokeCLI(t, dir, input, 0, "simulated", "send", "--json", "--confirm")
	if !sent.Demo || sent.ID == "" || draft.ID == "" || sent.ID == draft.ID || len(updates) != 2 ||
		<-updates != (outgoingUpdate{sender, "drafts"}) || <-updates != (outgoingUpdate{sender, "sent"}) {
		t.Fatalf("unexpected simulation result or window events: %+v", sent)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	offline := invokeCLI(t, dir, "private-preview", 0, "simulated", "send", "--from", sender, "--to", "a@example.org", "--subject", "Test", "--body-file", "-", "--confirm")
	s, err = service.New(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ folder, id string }{{"drafts", draft.ID}, {"sent", sent.ID}, {"sent", offline.ID}} {
		got := s.Read(ctx, service.MailQuery{Email: sender, Folder: item.folder, ID: item.id})
		if got.Error != "" || len(got.Messages) != 1 || got.Messages[0].Body != "private-preview" {
			t.Fatalf("missing saved %s mail", item.folder)
		}
	}
}

func TestCLIRechecksRequestsOnOwner(t *testing.T) {
	s, err := service.New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []mailcli.Request{
		{Command: "send"},
		{Command: "send", Confirm: true, DryRun: true},
		{Command: "send", Confirm: true, Letter: service.Letter{ID: "draft", From: "lin@example.com"}},
		{Command: "draft", Letter: service.Letter{HTML: "<p>Body</p>", From: "lin@example.com"}},
		{Command: "mail.read"},
	} {
		if r := mailcli.Execute(t.Context(), s, req); r.ExitCode() != 2 {
			t.Fatalf("invalid request not blocked: %+v", r)
		}
	}
}

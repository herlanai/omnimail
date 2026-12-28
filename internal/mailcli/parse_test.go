package mailcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestParseCommands(t *testing.T) {
	accounts, err := Parse([]string{"accounts"}, nil)
	if err != nil || !reflect.DeepEqual(accounts, Request{Command: "accounts"}) {
		t.Fatalf("accounts: %+v %v", accounts, err)
	}
	in := strings.NewReader("你好，\n\n欢迎参加会议。\n")
	draft, err := Parse([]string{
		"draft", "--from=me@example.org", "--to", `"Doe, Jane" <jane@example.org>`, "--to", "b@example.org,c@example.org",
		"--cc=a@example.org", "--cc", "d@example.org", "--bcc", "e@example.org", "--bcc=f@example.org",
		"--subject", "会议", "--body-file", "-",
	}, in)
	l := draft.Letter
	if err != nil || draft.Command != "draft" || draft.Confirm || draft.DryRun ||
		l.From != "me@example.org" || l.Subject != "会议" || l.Body != "你好，\n\n欢迎参加会议。\n" ||
		l.To != `"Doe, Jane" <jane@example.org>, b@example.org,c@example.org` ||
		l.Cc != "a@example.org, d@example.org" || l.Bcc != "e@example.org, f@example.org" {
		t.Fatalf("draft: %+v %v", draft, err)
	}
	send, err := Parse([]string{"send", "--from", l.From, "--body", "Hello"}, nil)
	if err != nil || send.Command != "send" || send.Confirm || send.DryRun || send.Letter.Body != "Hello" {
		t.Fatalf("the caller must handle missing confirmation: %+v %v", send, err)
	}
}

func TestParseFilesAndJSON(t *testing.T) {
	dir := t.TempDir()
	text, binary := filepath.Join(dir, "示例.txt"), filepath.Join(dir, "item.bin")
	for file, body := range map[string]string{text: "Hello\n", binary: "\x00\x01\xff"} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Parse([]string{"send", "--confirm", "--from", "me@example.org", "--to", "you@example.org",
		"--subject", "Issue 1", "--cc", "copy@example.org", "--bcc", "secret@example.org", "--body-file", text,
		"--attach", binary, "--attach", text}, nil)
	want := []mailbox.Attachment{{Name: "item.bin", Data: "AAH/"}, {Name: "示例.txt", Data: "SGVsbG8K"}}
	if err != nil || !got.Confirm || got.DryRun || got.Letter.Body != "Hello\n" || !reflect.DeepEqual(got.Letter.Attachments, want) {
		t.Fatalf("files: %+v %v", got, err)
	}
	raw, err := json.Marshal(map[string]any{
		"from": "me@example.org", "to": "you@example.org", "subject": "Issue 1", "body": "Hello\n",
		"cc": "copy@example.org", "bcc": "secret@example.org", "attachments": []string{binary, text},
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := Parse([]string{"send", "--json", "--dry-run"}, strings.NewReader(string(raw)+"\n"))
	if err != nil || preview.Confirm || !preview.DryRun || !reflect.DeepEqual(got.Letter, preview.Letter) {
		t.Fatalf("JSON: %+v %v", preview, err)
	}
	confirmed, err := Parse([]string{"send", "--confirm", "--json"}, strings.NewReader(string(raw)))
	if err != nil || !reflect.DeepEqual(got, confirmed) {
		t.Fatalf("confirmation must be a CLI option: %+v %v", confirmed, err)
	}
}

func TestParseInvalidAndPrivate(t *testing.T) {
	const secret = "private-value"
	reject := func(args []string, input string) {
		t.Helper()
		r, err := Parse(args, strings.NewReader(input))
		if err == nil || strings.Contains(err.Error(), secret) || !reflect.DeepEqual(r, Request{}) {
			t.Fatalf("expected safe rejection of %q and %d input bytes", args, len(input))
		}
	}
	const letter = `{"from":"private-value"}`
	for _, args := range [][]string{
		nil, {secret}, {"accounts", "--json"}, {"draft"}, {"send", "--from", " "},
		{"draft", "--from", secret, "--dry-run"}, {"draft", "--from", secret, "--confirm"},
		{"send", "--from", secret, "--confirm", "--dry-run"}, {"send", "--from", secret, "--confirm=" + secret},
		{"send", "--from", secret, "--confirm", "--confirm"}, {"send", "--from", secret, "--" + secret},
		{"send", "--from", secret, secret}, {"draft", "--from", secret, "--from=other"},
		{"draft", "--from", secret, "--body-file=-", "--body="}, {"send", "--from", secret, "--subject"},
		{"draft", "--from", secret, "--attach", filepath.Join(t.TempDir(), secret)},
		{"draft", "--from", secret, "--attach", t.TempDir()}, {"draft", "--from", secret, "--attach", os.DevNull},
		{"draft", "--from", secret, "--body-file", os.DevNull}, {"draft", "--from", secret, "--body", "\xff"},
		{"draft", "--json", "--from", secret}, {"send", "--body=", "--json"}, {"send", "--json", "--attach", secret},
	} {
		reject(args, letter)
	}
	for _, input := range []string{"", "[{}]", "{}", "null", letter + letter, letter + " trailing", letter[:len(letter)-1],
		`{"from":"private-value","confirm":true}`, `{"from":"private-value","dryRun":false}`,
		`{"from":"private-value","html":""}`, `{"from":"private-value","id":"draft"}`, `{"from":"x","private-value":"x"}`,
		`{"from":"private-value","From":"x"}`, `{"from":"private-value","fr\u006fm":"x"}`,
		`{"from":"private-value","to":["x"]}`, `{"from":"private-value","subject":null}`,
		`{"from":"private-value","attachments":null}`, `{"from":"x","attachments":[{"data":"private-value"}]}`,
		`{"from":"x","attachments":[],"attachments":[]}`} {
		reject([]string{"send", "--json", "--confirm"}, input)
	}
}

func TestParseLimits(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		limit int
	}{
		{[]string{"draft", "--from", "me@example.org", "--body-file", "-"}, 256 << 10},
		{[]string{"draft", "--json"}, 2 << 20},
	} {
		in := strings.NewReader(strings.Repeat("x", tc.limit+2))
		if _, err := Parse(tc.args, in); err == nil || in.Len() != 1 {
			t.Fatal("parser did not bound stdin")
		}
	}
	dir := t.TempDir()
	file, extra := filepath.Join(dir, "limit.bin"), filepath.Join(dir, "over.bin")
	if err := os.WriteFile(file, make([]byte, 5<<20), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extra, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"draft", "--from", "me@example.org", "--attach", file}
	if _, err := Parse(args, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(append(args, "--attach", extra), nil); err == nil {
		t.Fatal("aggregate attachment size not enforced")
	}
	args = args[:3]
	for range 20 {
		args = append(args, "--attach", extra)
	}
	if _, err := Parse(args, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(append(args, "--attach", extra), nil); err == nil {
		t.Fatal("attachment count not enforced")
	}
}

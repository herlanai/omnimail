package mailbox

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

type gmailExchange struct {
	command, reply string
}

var gmailLogin = gmailExchange{`LOGIN "test@example.com" "fake-app-password"`, "OK [CAPABILITY IMAP4rev1 X-GM-EXT-1] signed in"}
var gmailExamine = gmailExchange{"EXAMINE INBOX", "* 12 EXISTS\r\n* OK [UIDVALIDITY 84] IDs valid\r\nOK [READ-ONLY] examined"}

// Every command must match the transcript. In particular, category sync
// must not fetch message bodies or send STORE, SELECT or POP commands.
func gmailTranscript(t *testing.T, script ...gmailExchange) (gmailReader, error) {
	t.Helper()
	local, remote := net.Pipe()
	remote.SetDeadline(time.Now().Add(4 * time.Second))
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer remote.Close()
		io.WriteString(remote, "* OK [CAPABILITY IMAP4rev1] ready\r\n")
		r := bufio.NewReader(remote)
		for _, step := range script {
			line, err := r.ReadString('\n')
			tag, cmd, ok := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
			if err != nil || !ok || cmd != step.command {
				t.Errorf("got %q (%v), want %q", cmd, err, step.command)
				return
			}
			parts := strings.Split(step.reply, "\r\n")
			parts[len(parts)-1] = tag + " " + parts[len(parts)-1]
			if _, err := fmt.Fprint(remote, strings.Join(parts, "\r\n")+"\r\n"); err != nil {
				t.Error(err)
				return
			}
		}
		if extra, _ := r.ReadString('\n'); extra != "" {
			t.Errorf("unexpected command: %q", extra)
		}
	}()
	t.Cleanup(func() { local.Close(); <-done })
	return openGmail(Account{Username: "test@example.com", Password: "fake-app-password"}, local)
}

func TestGmailWireReadOnly(t *testing.T) {
	g, err := gmailTranscript(t, gmailLogin, gmailExamine,
		gmailExchange{"UID SEARCH 10:12 UNDELETED", "* SEARCH 101 103 109\r\nOK done"},
		gmailExchange{`UID SEARCH UID 101:109 UNDELETED X-GM-RAW "category:promotions"`, "* SEARCH 103\r\nOK done"},
		gmailExchange{`UID SEARCH UID 101:109 UNDELETED X-GM-RAW "category:social"`, "* SEARCH\r\nOK done"},
		gmailExchange{`UID SEARCH UID 101:109 UNDELETED X-GM-RAW "category:updates"`, "* SEARCH 109\r\nOK done"},
		gmailExchange{"UID FETCH 103,109 (UID ENVELOPE)", `* 11 FETCH (UID 103 ENVELOPE ("Wed, 30 Dec 2026 09:39:18 +0800" "=?GBK?B?tqm1pQ==?=" ((NIL NIL "sales" "example.com")) NIL NIL NIL NIL NIL NIL "<order@example.com>"))` + "\r\nOK done"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if validity, count := g.Status(); validity != 84 || count != 12 {
		t.Fatalf("status %d/%d", validity, count)
	}
	if uids, err := g.Recent(10, 12); err != nil || !slices.Equal(uids, []uint32{101, 103, 109}) {
		t.Fatalf("recent: %v %v", uids, err)
	}
	for _, tc := range []struct {
		category string
		want     []uint32
	}{
		{"promotions", []uint32{103}}, {"social", nil}, {"updates", []uint32{109}},
	} {
		if got, err := g.Category(101, 109, tc.category); err != nil || !slices.Equal(got, tc.want) {
			t.Fatalf("%s: %v %v", tc.category, got, err)
		}
	}
	rows, err := g.Envelopes([]uint32{103, 109})
	m := rows[103]
	if err != nil || len(rows) != 1 || m.From != "sales@example.com" || m.Subject != "订单" ||
		m.HeaderID != headerID("order@example.com") || !m.Date.Equal(time.Date(2026, 12, 30, 1, 39, 18, 0, time.UTC)) {
		t.Fatalf("wrong envelope: %+v %v", rows, err)
	}
	if _, err := g.Category(101, 109, "forums"); err == nil {
		t.Fatal("accepted unknown category")
	}
	if _, err := g.Recent(0, 12); err == nil {
		t.Fatal("accepted dynamic sequence")
	}
	if _, err := g.Envelopes([]uint32{0}); err == nil {
		t.Fatal("accepted dynamic UID")
	}
}

func TestGmailWireErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script []gmailExchange
	}{
		{"no extension", []gmailExchange{{gmailLogin.command, "OK [CAPABILITY IMAP4rev1] signed in"}}},
		{"login refused", []gmailExchange{{gmailLogin.command, "NO fake-app-password"}}},
		{"missing validity", []gmailExchange{gmailLogin, {gmailExamine.command, "* 12 EXISTS\r\nOK [READ-ONLY] examined"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := gmailTranscript(t, tc.script...); err != errGmailCategories {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	for _, reply := range []string{"OK no search response", "* SEARCH 104\r\nNO private server message", "* SEARCH 0\r\nOK done"} {
		g, err := gmailTranscript(t, gmailLogin, gmailExamine, gmailExchange{`UID SEARCH UID 101:109 UNDELETED X-GM-RAW "category:promotions"`, reply})
		if err != nil {
			t.Fatal(err)
		}
		if ids, err := g.Category(101, 109, "promotions"); err != errGmailCategories || ids != nil {
			t.Fatalf("invalid response %q yielded %v, %v", reply, ids, err)
		}
	}
}

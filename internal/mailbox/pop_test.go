package mailbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"
)

type exchange struct{ command, reply string }

func authenticated(steps ...exchange) []exchange {
	return append([]exchange{{"USER test", "+OK"}, {"PASS fixture-secret", "+OK"}}, steps...)
}

// One script per connection. Any unexpected command, including a deletion,
// a plaintext login or an extra retrieval, fails the test.
func testPOP(t *testing.T, startTLS bool, scripts ...[]exchange) Account {
	t.Helper()
	certs := httptest.NewTLSServer(nil)
	config := &tls.Config{Certificates: certs.TLS.Certificates, MinVersion: tls.VersionTLS12}
	roots := x509.NewCertPool()
	roots.AddCert(certs.Certificate())
	certs.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, script := range scripts {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			if !startTLS {
				conn = tls.Server(conn, config)
			}
			p := textproto.NewConn(conn)
			p.PrintfLine("+OK ready")
			for i, step := range script {
				line, err := p.ReadLine()
				if err != nil || line != step.command {
					t.Errorf("unexpected POP3 request at step %d: %q (%v)", i, line, err)
					break
				}
				if step.reply != "" {
					p.PrintfLine("%s", step.reply)
				}
				if line == "STLS" && step.reply == "+OK" {
					p = textproto.NewConn(tls.Server(conn, config))
				}
			}
			if line, err := p.ReadLine(); err == nil {
				t.Errorf("unexpected trailing POP3 command %q", line)
			}
			conn.Close()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-done
	})
	return Account{
		Protocol: "pop3", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, IncomingStartTLS: startTLS,
		Email: "test@example.org", Username: "test", Password: "fixture-secret", roots: roots,
	}
}

func TestPOPVerifyAndFetch(t *testing.T) {
	const raw = "+OK\r\nFrom: Reader <reader@example.org>\r\nTo: test@example.org\r\nCc: Copy <copy@example.org>\r\n" +
		"Date: Thu, 02 Jan 2025 12:00:00 +0000\r\nSubject: =?UTF-8?B?5L2g5aW9?=\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n" +
		"--x\r\nContent-Type: text/plain\r\n\r\n..Hello POP\r\n--x\r\nContent-Type: application/octet-stream\r\n" +
		"Content-Disposition: attachment; filename=test.txt\r\nContent-Transfer-Encoding: base64\r\n\r\nYWJj\r\n--x--\r\n."
	const rich = "+OK\r\nSubject: Old\r\nContent-Type: text/html\r\n\r\n<script>never</script><p>Old message</p>\r\n."
	quit := exchange{"QUIT", "+OK"}
	for _, start := range []bool{false, true} {
		t.Run(fmt.Sprintf("STARTTLS=%t", start), func(t *testing.T) {
			session := func(steps ...exchange) []exchange {
				script := authenticated(append(steps, quit)...)
				if start {
					script = append([]exchange{{"STLS", "+OK"}}, script...)
				}
				return script
			}
			a := testPOP(t, start, session(),
				session(exchange{"UIDL", "+OK\r\n2 stable\r\n1 old\r\n."},
					exchange{"LIST 2", "+OK 2 1024"}, exchange{"RETR 2", raw},
					exchange{"LIST 1", "+OK 1 1024"}, exchange{"RETR 1", rich}),
				session(exchange{"UIDL", "+OK\r\n1 stable\r\n2 next\r\n."},
					exchange{"LIST 2", "+OK 2 1024"}, exchange{"RETR 2", rich}),
			)
			ctx := t.Context()
			if err := Verify(ctx, a); err != nil {
				t.Fatal(err)
			}
			items, err := FetchPOP(ctx, a, nil)
			if err != nil || len(items) != 2 {
				t.Fatalf("unexpected first fetch: %v %v", items, err)
			}
			first := items[0]
			if !strings.HasPrefix(first.ID, "pop-") || first.Folder != "inbox" || !first.Unread || first.Date.Year() != 2025 ||
				first.FromName != "Reader" || first.From != "reader@example.org" || first.To != a.Email || first.Cc != "copy@example.org" ||
				first.Subject != "你好" || first.Preview != ".Hello POP" || first.Warning != "" ||
				!slices.Equal(first.Attachments, []Attachment{{Name: "test.txt", Data: "YWJj"}}) {
				t.Fatalf("incorrect POP metadata or MIME decoding: %+v", first)
			}
			if old := items[1]; old.ID == first.ID || old.Body != "Old message" || old.Markdown != "" || old.HTML != "" || old.Date.IsZero() {
				t.Fatalf("unexpected HTML fallback: %+v", old)
			}
			known := map[string]bool{items[0].ID: true, items[1].ID: true}
			next, err := FetchPOP(ctx, a, known)
			if err != nil || len(next) != 1 || known[next[0].ID] || len(known) != 2 {
				t.Fatalf("UIDL deduplication failed after renumbering: %v %v", next, err)
			}
		})
	}
}

func TestPOPReadOriginalMatchesOnlyRequestedUIDL(t *testing.T) {
	ctx := t.Context()
	const html = "+OK\r\nFrom: Example <sender@example.org>\r\nSubject: Report\r\nContent-Type: text/html\r\n\r\n" +
		"<a href=\"https://example.org/report\">Read report</a><script>unsafe</script>\r\n."
	quit := exchange{"QUIT", "+OK"}
	list := exchange{"UIDL", "+OK\r\n1 stable\r\n."}
	a := testPOP(t, false,
		authenticated(list, exchange{"LIST 1", "+OK 1 2048"}, exchange{"RETR 1", html}, quit),
		authenticated(exchange{"UIDL", "+OK\r\n3 latest\r\n2 stable\r\n1 reused\r\n."},
			exchange{"LIST 2", "+OK 2 2048"}, exchange{"RETR 2", html}, quit),
		authenticated(exchange{"UIDL", "+OK\r\n1 reused\r\n."}, quit),
		authenticated(exchange{"UIDL", "+OK\r\n1 stable\r\n2 stable\r\n."}),
		authenticated(list, exchange{"LIST 1", "+OK 1 10485761"}, quit),
		authenticated(list, quit),
	)
	rows, err := FetchPOP(ctx, a, nil)
	if err != nil || len(rows) != 1 {
		t.Fatal("failed to seed POP mailbox", err)
	}
	id := rows[0].ID
	m, err := ReadOriginal(ctx, a, "inbox", id)
	if err != nil || !m.Full || m.ID != id || m.Body != rows[0].Body || !strings.Contains(m.RichBody, "https://example.org/report") || strings.Contains(m.RichBody, "unsafe") {
		t.Fatalf("failed to recover the requested message: %+v, %v", m, err)
	}
	for _, want := range []string{ErrPOPOriginal.Error(), errPOPList.Error(), popOversized} {
		if _, err = ReadOriginal(ctx, a, "inbox", id); err == nil || err.Error() != want {
			t.Fatalf("expected %q, got %v", want, err)
		}
	}
	other := a
	other.Email = "another@example.org"
	if _, err := ReadOriginal(ctx, other, "inbox", id); !errors.Is(err, ErrPOPOriginal) {
		t.Fatal("POP ID crossed account boundaries", err)
	}
}

func TestPOPTLSAndAuthenticationFailures(t *testing.T) {
	for _, tc := range []struct {
		name             string
		start, untrusted bool
		script           []exchange
		want             error
	}{
		{"upgrade refused", true, false, []exchange{{"STLS", "-ERR no STLS"}}, errPOP},
		{"upgrade untrusted", true, true, []exchange{{"STLS", "+OK"}}, errPOP},
		{"implicit untrusted", false, true, nil, errPOP},
		{"auth failure", false, false, []exchange{{"USER test", "+OK"}, {"PASS fixture-secret", "-ERR fixture-secret"}}, errPOPAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testPOP(t, tc.start, tc.script)
			if tc.untrusted {
				a.roots = x509.NewCertPool()
			}
			if err := Verify(t.Context(), a); !errors.Is(err, tc.want) || strings.Contains(err.Error(), a.Password) {
				t.Fatalf("unexpected POP authentication response: %v", err)
			}
		})
	}
}

func TestPOPRejectsInvalidLists(t *testing.T) {
	for _, bad := range []string{"1 dupe\n2 dupe\n", "1 a\n1 b\n", "-1 a\n", "0 a\n", "1\n", "1 a\x00b\n", "1 " + strings.Repeat("x", 71) + "\n", "1 a injected\n"} {
		if _, err := parseUIDL([]byte(bad)); !errors.Is(err, errPOPList) {
			t.Fatalf("accepted malformed UIDL %q", bad)
		}
	}
	a := testPOP(t, false,
		authenticated(exchange{"UIDL", "-ERR secret"}),
		authenticated(exchange{"UIDL", "+OK\r\n1 dup\r\n2 dup\r\n."}),
		authenticated(exchange{"UIDL", "+OK\r\n1 a\r\n."}, exchange{"LIST 1", "+OK 2 10"}),
		authenticated(exchange{"UIDL", "+OK\r\n1 a\r\n."}, exchange{"LIST 1", "+OK 1 1"}, exchange{"RETR 1", "-ERR secret"}),
	)
	for _, want := range []error{errPOPUIDL, errPOPList, errPOPRead, errPOPRead} {
		if got, err := FetchPOP(t.Context(), a, nil); !errors.Is(err, want) || len(got) != 0 {
			t.Fatalf("expected %v, got %v %v", want, got, err)
		}
	}
}

func TestPOPDownloadLimits(t *testing.T) {
	var listing strings.Builder
	listing.WriteString("+OK\r\n")
	for i := 1; i <= popBatchCount+1; i++ {
		fmt.Fprintf(&listing, "%d item%d\r\n", i, i)
	}
	listing.WriteString(".")
	steps := authenticated(exchange{"UIDL", listing.String()})
	for i := popBatchCount + 1; i > 1; i-- {
		steps = append(steps, exchange{fmt.Sprintf("LIST %d", i), fmt.Sprintf("+OK %d %d", i, popMessageLimit+1)})
	}
	steps = append(steps, exchange{"QUIT", "+OK"})
	const msg = "+OK\r\nSubject: budget\r\n\r\nmessage\r\n."
	a := testPOP(t, false, steps, authenticated(
		exchange{"UIDL", "+OK\r\n1 a\r\n2 b\r\n3 c\r\n."},
		exchange{"LIST 3", "+OK 3 10485760"}, exchange{"RETR 3", msg},
		exchange{"LIST 2", "+OK 2 10485760"}, exchange{"RETR 2", msg},
		exchange{"LIST 1", "+OK 1 10485760"}, exchange{"QUIT", "+OK"},
	), authenticated(
		// Only one byte remains in the batch when a server lies about LIST 1.
		exchange{"UIDL", "+OK\r\n1 a\r\n2 b\r\n3 c\r\n4 d\r\n."},
		exchange{"LIST 4", "+OK 4 10485760"}, exchange{"RETR 4", msg},
		exchange{"LIST 3", "+OK 3 10485760"}, exchange{"RETR 3", msg},
		exchange{"LIST 2", "+OK 2 4194303"}, exchange{"RETR 2", msg},
		exchange{"LIST 1", "+OK 1 1"}, exchange{"RETR 1", msg},
	))
	if got, err := FetchPOP(t.Context(), a, nil); err != nil || len(got) != popBatchCount || got[0].Warning != popOversized {
		t.Fatalf("unexpected large message behavior: %d %v", len(got), err)
	}
	if got, err := FetchPOP(t.Context(), a, nil); err != nil || len(got) != 2 {
		t.Fatalf("batch budget exceeded: %d %v", len(got), err)
	}
	if got, err := FetchPOP(t.Context(), a, nil); !errors.Is(err, errPOPRead) || len(got) != 0 {
		t.Fatalf("accepted underreported size or returned partial batch: %d %v", len(got), err)
	}
}

func TestPOPTimeout(t *testing.T) {
	a := testPOP(t, false, []exchange{{"USER test", ""}})
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if err := Verify(ctx, a); err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("blocked POP connection did not stop at timeout")
	}
}

func TestPOPSendViaSMTPOnly(t *testing.T) {
	a, inbox := testSMTP(t, Account{Protocol: "pop3", Email: "test@example.org", roots: x509.NewCertPool()}, true)
	m := richMessage()
	got, err := Send(t.Context(), a, m)
	if err != nil || got.Warning != "" || got.ID == "" || got.Folder != "sent" || len(inbox) != 1 ||
		got.Bcc != m.Bcc || got.Markdown != m.Markdown || !slices.Equal(got.Attachments, m.Attachments) {
		t.Fatalf("expected SMTP submission only: %v %v", got, err)
	}
}

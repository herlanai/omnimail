package mailbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// A single TLS connection with explicit capabilities, EXAMINE snapshot and
// unsolicited updates. The in-memory IMAP server always advertises IDLE.
func idleAccount(t *testing.T, supportsIdle bool, status string, idle func(*textproto.Conn)) Account {
	t.Helper()
	certs := httptest.NewTLSServer(nil)
	roots := x509.NewCertPool()
	roots.AddCert(certs.Certificate())
	config := &tls.Config{Certificates: certs.TLS.Certificates, MinVersion: tls.VersionTLS12}
	certs.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", config)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(4 * time.Second))
		p := textproto.NewConn(conn)
		caps := "IMAP4rev1"
		if supportsIdle {
			caps += " IDLE"
		}
		p.PrintfLine("* OK ready")
		for {
			line, err := p.ReadLine()
			if err != nil {
				return
			}
			tag, rest, _ := strings.Cut(line, " ")
			command, _, _ := strings.Cut(rest, " ")
			switch command {
			case "LOGIN":
				p.PrintfLine("%s OK [CAPABILITY %s] logged in", tag, caps)
				continue
			case "CAPABILITY":
				p.PrintfLine("* CAPABILITY %s", caps)
			case "EXAMINE":
				p.PrintfLine("* OK [UIDVALIDITY 72] valid")
				p.PrintfLine("%s", status)
			case "FETCH":
				p.PrintfLine("* 1 FETCH (UID 95 ENVELOPE (NIL \"hello\" NIL NIL NIL NIL NIL NIL NIL NIL) BODY[]<0> {2}\r\nOK)")
			case "IDLE":
				if idle == nil {
					t.Error("unexpected IDLE")
					return
				}
				p.PrintfLine("+ idling")
				idle(p)
				return
			default:
				t.Errorf("unexpected IMAP command %s", command)
				return
			}
			p.PrintfLine("%s OK done", tag)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-done
	})
	return Account{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Email: "me@example.org", Password: "test", roots: roots}
}

func TestListWithCursor(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   InboxCursor
	}{
		{"* 0 EXISTS\r\n* OK [UIDNEXT 20] next", InboxCursor{Validity: 72, UID: 19}},
		{"* 1 EXISTS", InboxCursor{Validity: 72, UID: 95, Count: 1}},
		{"* 1 EXISTS\r\n* OK [UIDNEXT 104] next", InboxCursor{Validity: 72, UID: 103, Count: 1}},
	} {
		a := idleAccount(t, true, tc.status, nil)
		items, cursor, err := ListWithCursor(t.Context(), a, "inbox", 10, nil)
		if err != nil || cursor != tc.want || len(items) != int(tc.want.Count) {
			t.Fatalf("got %v (%d messages), %v, want %v", cursor, len(items), err, tc.want)
		}
		if len(items) > 0 {
			if uid, ok := InboxUID(items[0].ID); !ok || uid != 95 {
				t.Fatalf("could not recover UID: %d", uid)
			}
		}
	}
}

func TestWaitForArrival(t *testing.T) {
	const status = "* 1 EXISTS\r\n* OK [UIDNEXT 96] next"
	last := InboxCursor{Validity: 72, UID: 95, Count: 1}
	for _, tc := range []struct {
		name string
		last InboxCursor
	}{
		{"uid changed", InboxCursor{Validity: 72, UID: 94, Count: 1}},
		{"validity changed", InboxCursor{Validity: 71, UID: 95, Count: 1}},
		{"count changed", InboxCursor{Validity: 72, UID: 95}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := idleAccount(t, true, status, nil)
			if err := WaitForArrival(t.Context(), a, tc.last); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("polling fallback", func(t *testing.T) {
		a := idleAccount(t, false, status, nil)
		if err := WaitForArrival(t.Context(), a, last); !errors.Is(err, ErrNoIdle) {
			t.Fatalf("expected ErrNoIdle, got %v", err)
		}
	})
	t.Run("arrival", func(t *testing.T) {
		a := idleAccount(t, true, status, func(p *textproto.Conn) {
			p.PrintfLine("* 2 EXISTS\r\n* 3 EXISTS\r\n* 4 EXISTS")
			if line, err := p.ReadLine(); err != nil || line != "DONE" {
				t.Errorf("client did not exit IDLE: %q %v", line, err)
			}
		})
		if err := WaitForArrival(t.Context(), a, last); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("disconnect", func(t *testing.T) {
		a := idleAccount(t, true, status, func(*textproto.Conn) {})
		if err := WaitForArrival(t.Context(), a, last); !errors.Is(err, errUnavailable) {
			t.Fatalf("expected disconnect, got %v", err)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		a := idleAccount(t, true, status, func(p *textproto.Conn) {
			cancel()
			p.ReadLine()
		})
		if err := WaitForArrival(ctx, a, last); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	})
}

//go:build darwin || linux

package mailcli

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func acquireSession(t *testing.T, dir string) *Session {
	t.Helper()
	s, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sessionPath(t *testing.T, dir string) string {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	path, err := socketPath(info)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSessionDirectoryOwnership(t *testing.T) {
	root := t.TempDir()
	dir, alias := filepath.Join(root, strings.Repeat("d", 140)), filepath.Join(root, "alias")
	s := acquireSession(t, dir)
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	if second, err := Acquire(alias); !errors.Is(err, ErrBusy) {
		t.Fatalf("alias opened a second workspace: %v, %v", second, err)
	}
	req := Request{Command: "send", DryRun: true}
	req.Letter.Body = "Local only"
	if _, err := Call(t.Context(), alias, req); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("offline session accepted a request: %v", err)
	}
	if err := s.Serve(t.Context(), func(ctx context.Context, r Request) Result {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) < 2*time.Minute || !r.DryRun || r.Confirm || r.Letter.Body != req.Letter.Body {
			t.Error("missing request data or execution deadline")
		}
		return Result{OK: true, Status: r.Command}
	}); err != nil {
		t.Fatal(err)
	}
	if r, err := Call(t.Context(), alias, req); err != nil || !r.OK || r.Status != req.Command {
		t.Fatalf("alias call failed: %+v %v", r, err)
	}
	other := filepath.Join(root, "independent")
	acquireSession(t, other)
	if _, err := Call(t.Context(), other, req); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("request crossed workspace boundaries: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	acquireSession(t, alias)
	if _, err := Call(t.Context(), dir, req); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("closed session accepted a request: %v", err)
	}
}

func TestSessionDrainsBeforeUnlock(t *testing.T) {
	dir := t.TempDir()
	s := acquireSession(t, dir)
	started, stopped, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	if err := s.Serve(t.Context(), func(ctx context.Context, r Request) Result {
		close(started)
		<-ctx.Done()
		close(stopped)
		<-release
		return Result{Status: "canceled"}
	}); err != nil {
		t.Fatal(err)
	}
	called, closed := make(chan error, 1), make(chan error, 1)
	go func() { _, err := Call(t.Context(), dir, Request{Command: "accounts"}); called <- err }()
	select {
	case <-started:
	case err := <-called:
		t.Fatalf("call did not reach handler: %v", err)
	}
	go func() { closed <- s.Close() }()
	<-stopped
	if _, err := Acquire(dir); !errors.Is(err, ErrBusy) {
		t.Errorf("lock released with a pending command: %v", err)
	}
	close(release)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if err := <-called; err != nil {
		t.Fatal(err)
	}
	acquireSession(t, dir)
}

func TestSessionNoRetryOnMissingReply(t *testing.T) {
	dir := t.TempDir()
	acquireSession(t, dir)
	ln, err := net.Listen("unix", sessionPath(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		ln.Close()
		io.Copy(io.Discard, conn)
		conn.Close()
	}()
	if _, err := Call(t.Context(), dir, Request{Command: "draft"}); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("lost reply reported as success or safe to retry: %v", err)
	}
}

func TestSessionProtectsExistingFile(t *testing.T) {
	dir := t.TempDir()
	s := acquireSession(t, dir)
	path := sessionPath(t, dir)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	defer os.Remove(path)
	if err := s.Serve(t.Context(), func(context.Context, Request) Result { return Result{} }); err == nil {
		t.Fatal("listener replaced an unrelated file")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatal("unrelated file removed")
	}
}

func TestSessionRecoversOnlyStaleSocket(t *testing.T) {
	dir := t.TempDir()
	s := acquireSession(t, dir)
	path := sessionPath(t, dir)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Net: "unix", Name: path})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	defer ln.Close()
	handle := func(context.Context, Request) Result { return Result{OK: true} }
	if err := s.Serve(t.Context(), handle); !errors.Is(err, ErrBusy) {
		t.Fatal("replaced live socket")
	}
	ln.Close()
	if err := s.Serve(t.Context(), handle); err != nil {
		t.Fatalf("failed to recover stale socket: %v", err)
	}
}

func TestSessionRequiresOneBoundedDocument(t *testing.T) {
	for _, raw := range []string{"{}{}", "{}" + strings.Repeat(" ", maxFrame)} {
		if err := readFrame(strings.NewReader(raw), &Request{}); err == nil {
			t.Fatal("invalid request accepted")
		}
	}
}

//go:build darwin || linux

package mailcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

const (
	Supported   = true
	maxFrame    = 10 << 20
	ioTimeout   = 10 * time.Second
	execTimeout = 3 * time.Minute
)

type Session struct {
	mu      sync.Mutex
	dir     *os.File
	cancel  context.CancelFunc
	workers sync.WaitGroup
}

// Acquire locks the directory itself, so aliases share a lock and there's
// no lock file to unlink or recreate while another process owns it.
func Acquire(dir string) (*Session, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return &Session{dir: f}, nil
}

// Keep the path shorter than Darwin's sun_path even for long or aliased
// data paths. Never follow a symlink or trust another user's socket directory.
func socketPath(info os.FileInfo) (string, error) {
	uid := os.Geteuid()
	root := fmt.Sprintf("/tmp/omnimail-%d", uid)
	if err := os.Mkdir(root, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	d, err := os.Lstat(root)
	if err != nil || !d.IsDir() || d.Mode().Perm() != 0700 || int(d.Sys().(*syscall.Stat_t).Uid) != uid {
		return "", errors.New("unsafe OmniMail socket directory")
	}
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%s/%x-%x.sock", root, st.Dev, st.Ino), nil
}

// Serve starts the desktop endpoint only after the service is ready. An
// offline CLI session keeps just the lock and never accepts requests.
func (s *Session) Serve(ctx context.Context, handle func(context.Context, Request) Result) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == nil || s.cancel != nil || handle == nil || ctx.Err() != nil {
		return ErrUnavailable
	}
	info, err := s.dir.Stat()
	if err != nil {
		return err
	}
	path, err := socketPath(info)
	if err != nil {
		return err
	}
	// A crash can leave a socket behind. Never unlink a live listener.
	if old, err := os.Lstat(path); err == nil && old.Mode()&os.ModeSocket != 0 {
		if int(old.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
			return ErrUnavailable
		}
		c, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			c.Close()
			return ErrBusy
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	ln.SetUnlinkOnClose(false)
	bound, err := os.Lstat(path)
	if err != nil {
		ln.Close()
		return err
	}
	ctx, s.cancel = context.WithCancel(ctx)
	context.AfterFunc(ctx, func() { ln.Close() })
	s.workers.Go(func() {
		defer func() {
			ln.Close()
			if current, err := os.Lstat(path); err == nil && os.SameFile(bound, current) {
				os.Remove(path)
			}
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.workers.Go(func() { serveCommand(ctx, conn, handle) })
		}
	})
	return nil
}

func serveCommand(ctx context.Context, conn net.Conn, handle func(context.Context, Request) Result) {
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(ioTimeout))
	stop := context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Now()) })
	var req Request
	err := readFrame(conn, &req)
	stop()
	if err != nil || ctx.Err() != nil {
		return
	}
	run, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()
	result := handle(run, req)
	conn.SetWriteDeadline(time.Now().Add(ioTimeout))
	json.NewEncoder(conn).Encode(result)
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == nil {
		return nil
	}
	if s.cancel != nil {
		s.cancel()
		s.workers.Wait()
	}
	err := s.dir.Close()
	s.dir = nil
	return err
}

// A connection carries exactly one request followed by a write half-close,
// then one reply. Parse only complete, bounded JSON documents.
func readFrame(r io.Reader, v any) error {
	buf, err := io.ReadAll(io.LimitReader(r, maxFrame+1))
	if err != nil {
		return err
	}
	if len(buf) > maxFrame {
		return errors.New("OmniMail IPC message too large")
	}
	return json.Unmarshal(buf, v)
}

// Call only reports ErrUnavailable before submission. Once a write has
// started a lost reply can mean a sent email, so never retry or fall back.
func Call(ctx context.Context, dir string, req Request) (Result, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return Result{}, ErrUnavailable
	}
	path, err := socketPath(info)
	if err != nil {
		return Result{}, ErrUnavailable
	}
	dialer := net.Dialer{Timeout: ioTimeout}
	c, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return Result{}, ErrUnavailable
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(execTimeout + 2*ioTimeout))
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return Result{}, err
	}
	if err := c.(*net.UnixConn).CloseWrite(); err != nil {
		return Result{}, err
	}
	var result Result
	err = readFrame(c, &result)
	return result, err
}

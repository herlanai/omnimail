//go:build !darwin && !linux

package mailcli

import "context"

const Supported = false

// Keep the desktop app usable without enabling unlocked CLI writes.
type Session struct{}

func Acquire(string) (*Session, error)                                              { return &Session{}, nil }
func (*Session) Serve(context.Context, func(context.Context, Request) Result) error { return nil }
func (*Session) Close() error                                                       { return nil }
func Call(context.Context, string, Request) (Result, error)                         { return Result{}, ErrUnavailable }

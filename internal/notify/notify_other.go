//go:build !darwin

package notify

import "context"

func Listen(func(string)) error { return ErrUnsupported }

func show(context.Context, string, string, string, string) error {
	return ErrUnsupported
}

func ChineseLocale() bool { return false }

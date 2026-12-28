//go:build !darwin

package notify

import "context"

func show(context.Context, string, string, string, string) error {
	return ErrUnsupported
}

func ChineseLocale() bool { return false }

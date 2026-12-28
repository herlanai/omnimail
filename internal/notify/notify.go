// Package notify delivers local notifications from the desktop app.
package notify

import (
	"context"
	"errors"
)

var (
	ErrUnsupported = errors.New("system notifications require the packaged OmniMail app")
	ErrDenied      = errors.New("notifications are disabled for OmniMail")
)

// Show waits for system authorization and submission, not for the user to
// click the notification. Call it from a worker, never the UI thread.
func Show(ctx context.Context, id, title, subtitle, body string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == "" || title == "" {
		return errors.New("missing notification identifier or title")
	}
	return show(ctx, id, title, subtitle, body)
}

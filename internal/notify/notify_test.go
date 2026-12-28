package notify

import (
	"context"
	"errors"
	"testing"
)

func TestShowCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Show(ctx, "inbox-1", "New mail", "lin@example.com", "Meeting"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled notification: %v", err)
	}
}

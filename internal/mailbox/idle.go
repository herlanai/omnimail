package mailbox

import (
	"context"
	"errors"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// InboxCursor is scoped to one account. UID includes gaps and expunged
// messages, so a deletion never causes repeated syncs against UIDNEXT.
type InboxCursor struct {
	Validity uint32
	UID      uint32
	Count    uint32
}

func inboxCursor(f folder) InboxCursor {
	cursor := InboxCursor{Validity: f.UIDValidity, Count: f.NumMessages}
	if f.UIDNext != 0 {
		cursor.UID = uint32(f.UIDNext) - 1
	}
	return cursor
}

// InboxUID extracts the sequence within a known INBOX UIDVALIDITY. It
// does not establish ownership of an opaque ID or authorize reading it.
func InboxUID(id string) (uint32, bool) {
	uid, err := lookupUID(id)
	return uint32(uid), err == nil
}

var ErrNoIdle = errors.New("IMAP 服务器不支持 IDLE")

// WaitForArrival waits for an INBOX change on a dedicated read-only session.
// The caller re-lists to determine which messages are new and unread.
func WaitForArrival(ctx context.Context, a Account, last InboxCursor) (err error) {
	// Cancellation also interrupts blocking LOGIN, EXAMINE and IDLE commands.
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()

	// The IMAP decoder must never block on a burst of unilateral updates.
	changed := make(chan struct{}, 1)
	wake := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	updates := &imapclient.UnilateralDataHandler{
		Mailbox: func(data *imapclient.UnilateralDataMailbox) {
			if data.NumMessages != nil && *data.NumMessages != last.Count {
				wake()
			}
		},
		Expunge: func(uint32) { wake() },
	}
	s, err := connectIMAP(ctx, a, 90*time.Second, updates)
	if err != nil {
		return err
	}
	defer s.close()
	f, err := s.open("inbox", true)
	if err != nil {
		return err
	}
	// Catch arrivals between the last FETCH and the new IDLE connection.
	now := inboxCursor(f)
	if now.Validity != last.Validity || now.Count != last.Count || now.UID > last.UID {
		return nil
	}
	if !s.Caps().Has(imap.CapIdle) {
		return ErrNoIdle
	}
	idle, err := s.Idle()
	if err != nil {
		return errUnavailable
	}
	defer idle.Close()
	// Wait also completes on disconnect. Closing the session always releases
	// it, even if a server never acknowledges DONE.
	disconnected := make(chan struct{})
	go func() {
		_ = idle.Wait()
		close(disconnected)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-changed:
		return nil
	case <-disconnected:
		return errUnavailable
	}
}

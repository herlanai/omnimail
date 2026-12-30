package mailbox

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/emersion/go-message/mail"
)

// IMAP ENVELOPE and go-message both return parsed IDs without angle
// brackets. Match them exactly without exposing the original header values.
func headerID(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:16])
}

const maxParents = 20

func parentIDs(self string, references, replies []string) []string {
	// In-Reply-To usually repeats the final References entry. Keep the
	// closest distinct ancestors even when a header repeats or cites itself.
	var ids []string
	for _, list := range [][]string{replies, references} {
		for _, id := range slices.Backward(list) {
			if len(ids) == maxParents {
				break
			}
			key := headerID(id)
			if key != "" && key != self && !slices.Contains(ids, key) {
				ids = append(ids, key)
			}
		}
	}
	slices.Reverse(ids)
	return ids
}

func (m *Message) readThreadHeaders(h *mail.Header) {
	id, _ := h.MessageID()
	references, _ := h.MsgIDList("References")
	replies, _ := h.MsgIDList("In-Reply-To")
	m.HeaderID = headerID(id)
	m.ParentIDs = parentIDs(m.HeaderID, references, replies)
}

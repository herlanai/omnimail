package mailbox

import (
	"context"
	"maps"
	"slices"

	"github.com/emersion/go-imap/v2"
)

func expectedUIDs(ids []string) (map[imap.UID]string, error) {
	expected := make(map[imap.UID]string, len(ids))
	for _, id := range ids {
		uid, err := lookupUID(id)
		if err != nil || expected[uid] != "" && expected[uid] != id {
			return nil, errStale
		}
		expected[uid] = id
	}
	return expected, nil
}

// MarkFolderRead uses one read-write SELECT for the source mailbox. The result
// contains only confirmed Seen flags, including when a later batch fails.
func MarkFolderRead(ctx context.Context, a Account, key string, ids []string) (map[string]bool, error) {
	expected, err := expectedUIDs(ids)
	if err != nil || len(expected) == 0 {
		return nil, err
	}
	s, err := connect(ctx, a)
	if err != nil {
		return nil, err
	}
	defer s.close()
	f, err := s.open(key, false)
	if err != nil {
		return nil, err
	}
	if f.UIDValidity == 0 {
		return nil, errStale
	}
	confirmed := make(map[string]bool, len(expected))
	for batch := range slices.Chunk(slices.Sorted(maps.Keys(expected)), 100) {
		set := imap.UIDSetNum(batch...)
		rows, err := s.Fetch(set, &imap.FetchOptions{UID: true, Envelope: true, Flags: true}).Collect()
		if err != nil {
			return confirmed, errAction
		}
		var target imap.UIDSet
		for _, row := range rows {
			id := expected[row.UID]
			if row.UID == 0 || !set.Contains(row.UID) || row.Envelope == nil || !f.includes(row.Flags) ||
				s.id(f, row.UID, row.Envelope.MessageID) != id {
				continue
			}
			if slices.Contains(row.Flags, imap.FlagSeen) {
				confirmed[id] = true
			} else {
				target.AddNum(row.UID)
			}
		}
		if len(target) == 0 {
			continue
		}
		// UIDs cannot be reused in this selected mailbox. Add only Seen,
		// preserving flags changed by another client after the initial FETCH.
		flags := &imap.StoreFlags{Flags: []imap.Flag{imap.FlagSeen}, Op: imap.StoreFlagsAdd, Silent: true}
		if err := s.Store(target, flags, nil).Close(); err != nil {
			return confirmed, errAction
		}
		rows, err = s.Fetch(target, &imap.FetchOptions{UID: true, Flags: true}).Collect()
		if err != nil {
			return confirmed, errAction
		}
		for _, row := range rows {
			if row.UID != 0 && target.Contains(row.UID) && slices.Contains(row.Flags, imap.FlagSeen) && !slices.Contains(row.Flags, imap.FlagDeleted) {
				confirmed[expected[row.UID]] = true
			}
		}
	}
	if len(confirmed) != len(expected) {
		return confirmed, errAction
	}
	return confirmed, nil
}

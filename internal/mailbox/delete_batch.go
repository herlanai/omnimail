package mailbox

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/emersion/go-imap/v2"
)

var (
	errNoPurge = errors.New("服务器不支持安全彻底删除，邮件已保留")
	errPurge   = errors.New("未能确认邮件删除结果，请刷新文件夹后核对")
)

// DeleteBatch moves the selected messages to Trash. Only an explicit Trash
// source permits permanent deletion. Keys in the returned map are confirmed
// removals, even when a later batch fails. Values are new IDs when available.
func DeleteBatch(ctx context.Context, a Account, key string, ids []string, scope string) (map[string]string, error) {
	if scope != "all" && scope != "read" && scope != "unread" {
		return nil, errAction
	}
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
	var trash string
	unconfirmed := errMove
	if key == "trash" {
		unconfirmed = errPurge
		if !s.Caps().Has(imap.CapUIDPlus) || f.name == "INBOX" {
			return nil, errNoPurge
		}
	} else {
		// Never allow go-imap's COPY + STORE + EXPUNGE fallback.
		if !s.Caps().Has(imap.CapMove) {
			return nil, errNoMove
		}
		trash, err = s.folderName("trash")
		if err != nil {
			return nil, err
		}
		if trash == f.name {
			return nil, errNoMove
		}
	}

	confirmed := make(map[string]string, len(expected))
	for batch := range slices.Chunk(slices.Sorted(maps.Keys(expected)), 100) {
		set := imap.UIDSetNum(batch...)
		rows, err := s.Fetch(set, &imap.FetchOptions{UID: true, Envelope: true, Flags: true}).Collect()
		if err != nil {
			return confirmed, errAction
		}
		var target imap.UIDSet
		headers := make(map[imap.UID]string, len(rows))
		for _, row := range rows {
			if row.UID == 0 || !set.Contains(row.UID) || row.Envelope == nil || !f.includes(row.Flags) ||
				s.id(f, row.UID, row.Envelope.MessageID) != expected[row.UID] {
				continue
			}
			// Another client may have changed the read state since preview.
			if scope != "all" && slices.Contains(row.Flags, imap.FlagSeen) != (scope == "read") {
				continue
			}
			headers[row.UID] = row.Envelope.MessageID
			target.AddNum(row.UID)
		}
		if len(target) == 0 {
			continue
		}
		if key == "trash" {
			flags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
			if s.Store(target, flags, nil).Close() != nil || s.UIDExpunge(target).Close() != nil {
				return confirmed, errPurge
			}
		} else {
			ack, err := s.Move(target, trash).Wait()
			if err != nil {
				return confirmed, errMove
			}
			// Only pair UIDs for a complete, unambiguous COPYUID mapping.
			src, _ := ack.SourceUIDs.(imap.UIDSet)
			dst := copyUIDs(ack.DestUIDs, len(headers))
			if ack.UIDValidity != 0 && slices.Equal(src, target) && len(dst) == len(headers) {
				next := folder{key: "trash", name: trash, SelectData: &imap.SelectData{UIDValidity: ack.UIDValidity}}
				for i, uid := range slices.Sorted(maps.Keys(headers)) {
					confirmed[expected[uid]] = s.id(next, dst[i], headers[uid])
				}
				continue
			}
		}

		// UID EXPUNGE and MOVE without COPYUID may succeed for only a
		// subset. Confirm the UIDs are gone before dropping cached mail.
		left, err := s.Fetch(target, &imap.FetchOptions{UID: true}).Collect()
		if err != nil {
			return confirmed, unconfirmed
		}
		for _, row := range left {
			if row.UID == 0 {
				return confirmed, unconfirmed
			}
			delete(headers, row.UID)
		}
		for uid := range headers {
			confirmed[expected[uid]] = ""
		}
		if len(left) > 0 {
			return confirmed, unconfirmed
		}
	}
	if len(confirmed) != len(expected) {
		return confirmed, errStale
	}
	return confirmed, nil
}

// Bound expansion of server-supplied COPYUID ranges to the requested batch.
func copyUIDs(set imap.NumSet, count int) []imap.UID {
	ranges, _ := set.(imap.UIDSet)
	var result []imap.UID
	var last imap.UID
	for _, r := range ranges {
		if r.Start <= last || r.Stop < r.Start || r.Stop-r.Start >= imap.UID(count-len(result)) {
			return nil
		}
		for i := range r.Stop - r.Start + 1 {
			result = append(result, r.Start+i)
		}
		last = r.Stop
	}
	return result
}

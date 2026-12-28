package mailbox

import (
	"context"
	"errors"
	"slices"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

var (
	errAction = errors.New("无法更新邮件状态，请刷新列表后重试")
	errNoMove = errors.New("服务器不支持安全移动邮件，原邮件已保留")
	errMove   = errors.New("未能确认邮件移动结果，请刷新文件夹后核对")
)

// Action operates on exactly one message previously returned by List or Read.
// "check" verifies identity without fetching the body or changing flags.
func Action(ctx context.Context, a Account, key, id, action string) error {
	var flag imap.Flag
	switch action {
	case "read", "unread":
		flag = imap.FlagSeen
	case "star", "unstar":
		flag = imap.FlagFlagged
	case "trash", "junk", "inbox":
		_, err := Move(ctx, a, key, id, action)
		return err
	case "check":
	default:
		return errAction
	}
	s, err := connect(ctx, a)
	if err != nil {
		return err
	}
	defer s.close()
	_, row, err := s.selectedMessage(key, id, action == "check")
	if err != nil || action == "check" {
		return err
	}
	set := action == "read" || action == "star"
	if slices.Contains(row.Flags, flag) == set {
		return nil
	}
	op := imap.StoreFlagsAdd
	if !set {
		op = imap.StoreFlagsDel
	}
	target := imap.UIDSetNum(row.UID)
	if err := s.Store(target, &imap.StoreFlags{Flags: []imap.Flag{flag}, Op: op, Silent: true}, nil).Close(); err != nil {
		return errAction
	}
	rows, err := s.Fetch(target, &imap.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil || len(rows) != 1 || rows[0].UID != row.UID || slices.Contains(rows[0].Flags, flag) != set {
		return errAction
	}
	return nil
}

func (s *session) selectedMessage(key, id string, readOnly bool) (folder, *imapclient.FetchMessageBuffer, error) {
	uid, err := lookupUID(id)
	if err != nil {
		return folder{}, nil, err
	}
	f, err := s.open(key, readOnly)
	if err != nil {
		return folder{}, nil, err
	}
	rows, err := s.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true, Flags: true}).Collect()
	if err != nil || len(rows) != 1 {
		return folder{}, nil, errStale
	}
	row := rows[0]
	if f.UIDValidity == 0 || row.UID != uid || row.Envelope == nil || s.id(f, uid, row.Envelope.MessageID) != id ||
		slices.Contains(row.Flags, imap.FlagDeleted) || (key == "starred" && f.name == "INBOX" && !slices.Contains(row.Flags, imap.FlagFlagged)) {
		return folder{}, nil, errStale
	}
	return f, row, nil
}

// Move returns a new, folder-scoped ID only if the server supplied an
// unambiguous COPYUID. A successful move without one requires a list refresh.
func Move(ctx context.Context, a Account, key, id, destination string) (string, error) {
	switch destination {
	case "inbox", "trash", "junk":
	default:
		return "", errAction
	}
	s, err := connect(ctx, a)
	if err != nil {
		return "", err
	}
	defer s.close()
	f, row, err := s.selectedMessage(key, id, false)
	if err != nil {
		return "", err
	}
	dest, err := s.folderName(destination)
	if err != nil {
		return "", err
	}
	if dest == f.name {
		f.key = destination
		return s.id(f, row.UID, row.Envelope.MessageID), nil
	}
	// go-imap falls back to COPY + STORE + EXPUNGE on older servers.
	// Do not invoke that fallback, even if the server advertises UIDPLUS.
	if !s.Caps().Has(imap.CapMove) {
		return "", errNoMove
	}
	ack, err := s.Move(imap.UIDSetNum(row.UID), dest).Wait()
	if err != nil {
		return "", errMove
	}
	sourceUID := singleUID(ack.SourceUIDs)
	destUID := singleUID(ack.DestUIDs)
	if ack.UIDValidity == 0 || sourceUID != row.UID || destUID == 0 {
		return "", nil
	}
	next := folder{key: destination, name: dest, SelectData: &imap.SelectData{UIDValidity: ack.UIDValidity}}
	return s.id(next, destUID, row.Envelope.MessageID), nil
}

func singleUID(set imap.NumSet) imap.UID {
	uids, ok := set.(imap.UIDSet)
	if !ok || len(uids) != 1 || uids[0].Start != uids[0].Stop {
		return 0
	}
	return uids[0].Start
}

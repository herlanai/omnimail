package mailbox

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
)

const draftPrefix = "omnimail."

const DraftUnconfirmed = "未能确认草稿写入，请先刷新草稿箱，避免重复保存"

var errAppend = errors.New(DraftUnconfirmed)

// SaveDraft appends a new MIME message. An edit never removes the previous
// version before the server acknowledges its replacement. Warnings describe a
// committed APPEND that callers should not retry automatically.
func SaveDraft(ctx context.Context, a Account, m Message) (Message, error) {
	if m.From != "" && !strings.EqualFold(m.From, a.Email) {
		return Message{}, errors.New("请确认草稿的发件邮箱与当前账号一致")
	}
	m.From, m.Folder = a.Email, "drafts"
	m.Date, m.Warning, m.Unread = time.Now().Truncate(time.Second), "", false
	messageID := draftPrefix + rand.Text() + "@omnimail.local"
	raw, err := encodeDraft(m, messageID)
	if err != nil {
		return Message{}, err
	}
	m.Preview = preview(m.Body)
	s, err := connect(ctx, a)
	if err != nil {
		return Message{}, err
	}
	defer s.close()
	f, err := s.open("drafts", false)
	if err != nil {
		return Message{}, err
	}
	var old imap.UID
	if m.ID != "" {
		old, err = s.previousDraft(f, &m)
		if err != nil {
			return Message{}, err
		}
	}
	flags := []imap.Flag{imap.FlagDraft, imap.FlagSeen}
	if m.Starred {
		flags = append(flags, imap.FlagFlagged)
	}
	uid, err := s.appendMessage(f, raw, messageID, flags)
	if err != nil {
		return Message{}, errAppend
	}
	if uid == 0 || uid == old {
		m.ID = "pending-" + messageID
		m.Warning = "已写入新草稿，但服务器未返回可用编号。请刷新草稿箱后再编辑"
		return m, nil
	}
	m.ID = s.id(f, uid, messageID)
	if old != 0 && s.expungeDraft(old) != nil {
		m.Warning = "新草稿已保存，未能确认旧版本已移除，请刷新草稿箱"
	}
	return m, nil
}

func (s *session) appendMessage(f folder, raw []byte, messageID string, flags []imap.Flag) (imap.UID, error) {
	cmd := s.Append(f.name, int64(len(raw)), &imap.AppendOptions{Flags: flags})
	_, writeErr := cmd.Write(raw)
	if closeErr := cmd.Close(); writeErr != nil || closeErr != nil {
		return 0, errAppend
	}
	ack, err := cmd.Wait()
	if err != nil {
		return 0, errAppend
	}
	if ack.UIDValidity != 0 && ack.UIDValidity != f.UIDValidity {
		return 0, nil
	}
	if ack.UID != 0 {
		return ack.UID, nil
	}
	// Servers without APPENDUID may still support lookup by Message-ID.
	uid, _ := s.findMessage(messageID)
	return uid, nil
}

func (s *session) findMessage(messageID string) (imap.UID, error) {
	result, err := s.UIDSearch(&imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{
		{Key: "Message-ID", Value: "<" + messageID + ">"},
	}}, nil).Wait()
	if err != nil {
		return 0, err
	}
	if uids := result.AllUIDs(); len(uids) == 1 {
		return uids[0], nil
	}
	return 0, nil
}

// DeleteDraft is separate from Send. Only the caller that owns a confirmed
// submission can request cleanup using the exact saved ID.
func DeleteDraft(ctx context.Context, a Account, id string) error {
	if _, err := lookupUID(id); err != nil {
		return err
	}
	s, err := connect(ctx, a)
	if err != nil {
		return err
	}
	defer s.close()
	f, err := s.open("drafts", false)
	if err != nil {
		return err
	}
	uid, err := s.previousDraft(f, &Message{ID: id})
	if err != nil {
		return err
	}
	if uid == 0 {
		return errors.New("无法安全移除原草稿，已保留在草稿箱")
	}
	return s.expungeDraft(uid)
}

func (s *session) expungeDraft(uid imap.UID) error {
	target := imap.UIDSetNum(uid)
	flags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
	if uid == 0 || !s.Caps().Has(imap.CapUIDPlus) || s.Store(target, flags, nil).Close() != nil || s.UIDExpunge(target).Close() != nil {
		return errors.New("未能确认原草稿已移除，请刷新草稿箱")
	}
	return nil
}

func isOwnDraft(messageID string) bool {
	return strings.HasPrefix(messageID, draftPrefix) && strings.HasSuffix(messageID, "@omnimail.local")
}

// Keep other clients' drafts and any messages too large to fully read.
// Never issue a mailbox-wide EXPUNGE.
func (s *session) previousDraft(f folder, m *Message) (imap.UID, error) {
	uid, err := lookupUID(m.ID)
	if err != nil {
		return 0, err
	}
	rows, err := s.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{
		UID: true, Envelope: true, Flags: true, RFC822Size: true,
	}).Collect()
	if err != nil || len(rows) != 1 {
		return 0, errStale
	}
	row := rows[0]
	e := row.Envelope
	if e == nil || row.UID != uid || s.id(f, uid, e.MessageID) != m.ID || slices.Contains(row.Flags, imap.FlagDeleted) {
		return 0, errStale
	}
	m.Starred = m.Starred || slices.Contains(row.Flags, imap.FlagFlagged)
	if f.UIDValidity == 0 || !s.Caps().Has(imap.CapUIDPlus) || !slices.Contains(row.Flags, imap.FlagDraft) ||
		!isOwnDraft(e.MessageID) || row.RFC822Size > readBytes ||
		len(e.From) != 1 || !strings.EqualFold(e.From[0].Addr(), s.account.Email) {
		m.Warning = "已另存为新草稿，原草稿保留在邮箱中"
		return 0, nil
	}
	return uid, nil
}

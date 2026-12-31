package mailbox

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/mail"
	"golang.org/x/net/html"
)

const (
	previewBytes = 16 << 10
	readBytes    = 16 << 20
)

// A UID is only meaningful within a single account, folder and UIDVALIDITY.
// Include Message-ID as well to reject stale edits after a folder remap.
func (s *session) id(f folder, uid imap.UID, messageID string) string {
	a := s.account
	scope := fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s\x00%s\x00%d\x00%d\x00%s",
		a.Email, a.Host, a.Port, a.Username, f.key, f.name, f.UIDValidity, uid, messageID)
	sum := sha256.Sum256([]byte(scope))
	return fmt.Sprintf("imap-%d-%x", uid, sum[:16])
}

func lookupUID(id string) (imap.UID, error) {
	part, prefix := strings.CutPrefix(id, "imap-")
	num, digest, ok := strings.Cut(part, "-")
	n, err := strconv.ParseUint(num, 10, 32)
	if !prefix || !ok || len(digest) != 32 || err != nil || n == 0 {
		return 0, errStale
	}
	return imap.UID(n), nil
}

// List returns the newest messages first. Previews never set the Seen flag.
func List(ctx context.Context, a Account, key string, limit int) ([]Message, error) {
	items, _, err := list(ctx, a, key, limit, nil, nil, nil)
	return items, err
}

// ListCached reuses previews by scoped message ID and returns complete details
// for small messages fetched on this pass. The caller strips them from summaries.
func ListCached(ctx context.Context, a Account, key string, limit int, known map[string]Message) ([]Message, error) {
	items, _, err := ListWithCursor(ctx, a, key, limit, known)
	return items, err
}

// ListWithCursor returns the INBOX checkpoint from the same EXAMINE as
// the cached list, including when INBOX is empty.
func ListWithCursor(ctx context.Context, a Account, key string, limit int, known map[string]Message) ([]Message, InboxCursor, error) {
	return ListWithRetained(ctx, a, key, limit, known, nil)
}

// ListWithRetained also revalidates known INBOX messages filed in local
// folders outside the latest window, without downloading their bodies.
func ListWithRetained(ctx context.Context, a Account, key string, limit int, known map[string]Message, retained map[string]bool) ([]Message, InboxCursor, error) {
	if known == nil {
		known = map[string]Message{} // nil is reserved for the summary-only List.
	}
	return list(ctx, a, key, limit, known, retained, nil)
}

func list(ctx context.Context, a Account, key string, limit int, known map[string]Message, retained map[string]bool, batch *BodyBatch) ([]Message, InboxCursor, error) {
	s, err := connect(ctx, a)
	if err != nil {
		return nil, InboxCursor{}, err
	}
	if batch == nil {
		defer s.close()
	} else {
		batch.session = s
	}
	f, err := s.open(key, true)
	if err != nil {
		return nil, InboxCursor{}, err
	}
	var cursor InboxCursor
	if key == "inbox" {
		cursor = inboxCursor(f)
	}
	if f.NumMessages == 0 {
		return []Message{}, cursor, nil
	}
	if limit <= 0 {
		limit = 30
	}
	limit = min(limit, 100)
	n := min(f.NumMessages, uint32(limit))
	var set imap.NumSet = imap.SeqSet{{Start: f.NumMessages - n + 1, Stop: f.NumMessages}}
	if key == "starred" && f.name == "INBOX" {
		result, err := s.UIDSearch(&imap.SearchCriteria{
			Flag:    []imap.Flag{imap.FlagFlagged},
			NotFlag: []imap.Flag{imap.FlagDeleted},
		}, nil).Wait()
		if err != nil {
			return nil, InboxCursor{}, errFolder
		}
		ids := result.AllUIDs()
		if len(ids) == 0 {
			return []Message{}, cursor, nil
		}
		set = imap.UIDSetNum(ids[max(0, len(ids)-limit):]...)
	}
	if key != "inbox" || n == f.NumMessages {
		retained = nil
	}
	items, err := s.fetch(f, set, previewBytes, known, retained, batch)
	if err != nil {
		return nil, InboxCursor{}, err
	}
	if key == "inbox" {
		for _, m := range items {
			uid, _ := InboxUID(m.ID)
			cursor.UID = max(cursor.UID, uid)
		}
	}
	return items, cursor, nil
}

// Read requests a bounded message body without downloading remote HTML assets.
func Read(ctx context.Context, a Account, key, id string) (Message, error) {
	uid, err := lookupUID(id)
	if err != nil {
		return Message{}, err
	}
	s, err := connect(ctx, a)
	if err != nil {
		return Message{}, err
	}
	defer s.close()
	f, err := s.open(key, true)
	if err != nil {
		return Message{}, err
	}
	items, err := s.fetch(f, imap.UIDSetNum(uid), readBytes, nil, nil, nil)
	if err != nil {
		return Message{}, err
	}
	if len(items) != 1 || items[0].ID != id {
		return Message{}, errStale
	}
	return items[0], nil
}

// Without a dedicated Starred mailbox, a UID in INBOX only belongs to the
// Starred view while it remains flagged. Recheck before applying a mutation.
func (f folder) includes(flags []imap.Flag) bool {
	return !slices.Contains(flags, imap.FlagDeleted) &&
		(f.key != "starred" || f.name != "INBOX" || slices.Contains(flags, imap.FlagFlagged))
}

func (s *session) fetch(f folder, set imap.NumSet, size int64, known map[string]Message, retained map[string]bool, batch *BodyBatch) ([]Message, error) {
	full := size != previewBytes
	section := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: size}}
	options := &imap.FetchOptions{
		UID: true, Flags: true, Envelope: true, InternalDate: true, RFC822Size: true,
	}
	// With a cold cache, retrieve envelopes and previews in a single trip.
	// Never reuse a cached ID if the server omitted UIDVALIDITY.
	if f.UIDValidity == 0 && len(known) > 0 {
		known = map[string]Message{}
	}
	if len(known) == 0 {
		options.BodySection = []*imap.FetchItemBodySection{section}
	}
	rows, err := s.Fetch(set, options).Collect()
	if err != nil {
		return nil, errors.New("读取邮件失败，请刷新后重试")
	}
	if len(known) != 0 {
		if err := s.fetchMissing(f, rows, section, known); err != nil {
			return nil, err
		}
		if len(retained) > 0 {
			rows, err = s.fetchRetained(f, rows, known, retained)
			if err != nil {
				return nil, err
			}
		}
	}
	slices.SortFunc(rows, func(a, b *imapclient.FetchMessageBuffer) int {
		return cmp.Compare(b.SeqNum, a.SeqNum)
	})
	out := make([]Message, 0, len(rows))
	for _, row := range rows {
		e := row.Envelope
		if row.UID == 0 || e == nil || !f.includes(row.Flags) {
			continue
		}
		m := Message{
			ID: s.id(f, row.UID, e.MessageID), Folder: f.key, Subject: e.Subject, Date: e.Date,
			Unread:  !slices.Contains(row.Flags, imap.FlagSeen),
			Starred: slices.Contains(row.Flags, imap.FlagFlagged) || f.key == "starred",
		}
		if m.Date.IsZero() {
			m.Date = row.InternalDate
		}
		if len(e.From) > 0 {
			m.From, m.FromName = e.From[0].Addr(), e.From[0].Name
		}
		m.To, m.Cc, m.Bcc = addresses(e.To), addresses(e.Cc), addresses(e.Bcc)
		cached, hit := known[m.ID]
		raw := row.FindBodySection(section)
		if !hit && raw == nil {
			continue // Expunged between the envelope fetch and UID FETCH.
		}
		complete := row.RFC822Size > 0 && row.RFC822Size == int64(len(raw))
		if batch != nil && full && (!complete || batch.sizes[m.ID] != row.RFC822Size) {
			continue // The scoped ID, advertised size and fetched length must all match.
		}
		if hit {
			m.Preview = cached.Preview
			// ENVELOPE omits References. Keep the ancestry parsed on the
			// previous fetch of this exact, immutable UID.
			m.HeaderID, m.ParentIDs = cached.HeaderID, cached.ParentIDs
		} else if full || known != nil && complete {
			m.parseContent(raw, true)
			m.Full = complete && m.Warning == "" && f.UIDValidity != 0
			if f.key != "drafts" || !isOwnDraft(e.MessageID) {
				m.Markdown = ""
			}
			m.Preview = preview(m.Body)
			if row.RFC822Size > int64(len(raw)) {
				m.Warning = "邮件内容不完整，请在原邮箱查看完整正文和附件"
			}
		} else {
			partial := parsePreview(raw)
			m.Preview = preview(partial.Body)
			m.HeaderID, m.ParentIDs = partial.HeaderID, partial.ParentIDs
		}
		// Older cache entries and truncated headers can still use ENVELOPE.
		if m.HeaderID == "" {
			m.HeaderID = headerID(e.MessageID)
		}
		if len(m.ParentIDs) == 0 {
			m.ParentIDs = parentIDs(m.HeaderID, nil, e.InReplyTo)
		}
		if batch != nil && !full && len(out) < batchWindow && !cached.Full && !m.Full && m.Warning == "" {
			batch.consider(f, m.ID, row.UID, row.RFC822Size)
		}
		out = append(out, m)
	}
	return out, nil
}

// Only add exact, still-live identities from the same EXAMINE. A reused UID
// with a different UIDVALIDITY or Message-ID must never inherit a filing.
func (s *session) fetchRetained(f folder, rows []*imapclient.FetchMessageBuffer, known map[string]Message, retained map[string]bool) ([]*imapclient.FetchMessageBuffer, error) {
	pending := make(map[imap.UID]string)
	for id, keep := range retained {
		if !keep || known[id].Folder != f.key {
			continue
		}
		if uid, err := lookupUID(id); err == nil {
			pending[uid] = id
		}
	}
	for _, row := range rows {
		delete(pending, row.UID)
	}
	opts := &imap.FetchOptions{UID: true, Flags: true, Envelope: true, InternalDate: true}
	for batch := range slices.Chunk(slices.Sorted(maps.Keys(pending)), 100) {
		extra, err := s.Fetch(imap.UIDSetNum(batch...), opts).Collect()
		if err != nil {
			return nil, errors.New("读取邮件失败，请刷新后重试")
		}
		for _, row := range extra {
			if row.Envelope != nil && pending[row.UID] == s.id(f, row.UID, row.Envelope.MessageID) {
				rows = append(rows, row)
				delete(pending, row.UID)
			}
		}
	}
	return rows, nil
}

// Fetch only cache misses, in a single UID-based request. Sequence numbers
// may shift between requests, so never join responses by position or order.
func (s *session) fetchMissing(f folder, rows []*imapclient.FetchMessageBuffer, section *imap.FetchItemBodySection, known map[string]Message) error {
	missing := make(map[imap.UID]*imapclient.FetchMessageBuffer)
	var ids imap.UIDSet
	for _, row := range rows {
		if row.UID == 0 || row.Envelope == nil || slices.Contains(row.Flags, imap.FlagDeleted) {
			continue
		}
		if _, ok := known[s.id(f, row.UID, row.Envelope.MessageID)]; ok {
			continue
		}
		missing[row.UID] = row
		ids.AddNum(row.UID)
	}
	if len(ids) == 0 {
		return nil
	}
	bodies, err := s.Fetch(ids, &imap.FetchOptions{
		UID: true, Flags: true, BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return errors.New("读取邮件失败，请刷新后重试")
	}
	for _, body := range bodies {
		if row := missing[body.UID]; row != nil {
			row.BodySection, row.Flags = body.BodySection, body.Flags
		}
	}
	return nil
}

func addresses(list []imap.Address) string {
	var out []string
	for _, a := range list {
		if addr := a.Addr(); addr != "" {
			out = append(out, addr)
		}
	}
	return strings.Join(out, ", ")
}

func preview(body string) string {
	line := strings.Join(strings.Fields(body), " ")
	count := 0
	for i := range line {
		if count == 140 {
			return line[:i] + "…"
		}
		count++
	}
	return line
}

func parsePreview(raw []byte) Message {
	var m Message
	m.parseContent(raw, false)
	return m
}

func (m *Message) parseContent(raw []byte, full bool) {
	reader, _ := mail.CreateReader(bytes.NewReader(raw))
	if reader == nil {
		m.Warning = "邮件内容无法解析，请在原邮箱查看"
		return
	}
	defer reader.Close()
	m.readMIME(reader, full)
}

func (m *Message) readMIME(reader *mail.Reader, full bool) {
	m.readThreadHeaders(&reader.Header)
	var rich string
	var images relatedImages
	var invitation []byte
	left := int64(attachmentBytes)
	budget := int64(readBytes)
	for {
		p, err := reader.NextPart()
		if p == nil {
			if err != io.EOF {
				m.Warning = "邮件内容不完整，请在原邮箱查看"
			}
			break
		}
		cid := strings.Trim(p.Header.Get("Content-ID"), "<> \t")
		location := strings.TrimSpace(p.Header.Get("Content-Location"))
		if h, ok := p.Header.(*mail.AttachmentHeader); ok && full {
			// Some providers drop Content-Disposition from our related images.
			// Keep their data for reading but avoid a duplicate editor attachment.
			if strings.HasPrefix(cid, imageCIDPrefix) && strings.HasSuffix(cid, "@omnimail.local") {
				images.readPart(cid, location, p.Body)
				continue
			}
			name, _ := h.Filename()
			name = path.Base(strings.ReplaceAll(name, "\\", "/"))
			if !validName(name) {
				name = "附件"
				if kind, _, _ := h.ContentType(); kind == "text/calendar" {
					name = "invite.ics"
				}
			}
			data, err := io.ReadAll(io.LimitReader(p.Body, left+1))
			if err != nil || int64(len(data)) > left {
				m.Warning = "附件超过 5 MB 或内容不完整，请在原邮箱查看"
				continue
			}
			left -= int64(len(data))
			images.add(cid, location, data)
			m.Attachments = append(m.Attachments, Attachment{Name: name, Data: base64.StdEncoding.EncodeToString(data)})
			continue
		}
		h, ok := p.Header.(*mail.InlineHeader)
		if !ok {
			continue
		}
		kind, _, _ := h.ContentType()
		if full && kind == "text/calendar" && invitation == nil {
			// Invitations often arrive as a third multipart/alternative part.
			// Give explicit attachments priority over this optional copy.
			const maxInvite = 72 << 10
			data, err := io.ReadAll(io.LimitReader(p.Body, maxInvite+1))
			if err == nil && len(data) <= maxInvite && bytes.HasPrefix(bytes.TrimSpace(data), []byte("BEGIN:VCALENDAR")) {
				invitation = data
			}
			continue
		}
		if kind != "text/plain" && kind != "text/html" && kind != "text/markdown" {
			if full && (cid != "" || location != "") {
				images.readPart(cid, location, p.Body)
			}
			continue
		}
		// Truncated preview sections can end mid-character or mid-MIME part.
		data, readErr := io.ReadAll(io.LimitReader(p.Body, budget+1))
		if int64(len(data)) > budget {
			m.Warning = "邮件正文过大，请在原邮箱查看"
			break
		}
		if readErr != nil {
			m.Warning = "邮件正文不完整，请在原邮箱查看"
		}
		budget -= int64(len(data))
		txt := strings.ToValidUTF8(strings.ReplaceAll(string(data), "\r\n", "\n"), "")
		if strings.TrimSpace(txt) == "" {
			continue
		}
		switch kind {
		case "text/plain":
			if m.Body == "" {
				m.Body = txt
			}
			if !full {
				return
			}
		case "text/markdown":
			if m.Markdown == "" {
				m.Markdown = txt
			}
		case "text/html":
			if rich == "" {
				rich = txt
			}
		}
	}
	if full {
		m.RichBody = cleanRichBody(rich, images, true)
		if invitation != nil && int64(len(invitation)) <= left && !slices.ContainsFunc(m.Attachments, func(a Attachment) bool {
			return strings.EqualFold(path.Ext(a.Name), ".ics")
		}) {
			m.Attachments = append(m.Attachments, Attachment{Name: "invite.ics", Data: base64.StdEncoding.EncodeToString(invitation)})
		}
	}
	if m.Body == "" && !strings.Contains(m.Markdown, "data:image/") {
		m.Body = m.Markdown
	}
	if m.Body == "" && rich != "" {
		if m.RichBody != "" {
			rich = m.RichBody // Use the same visible content for both views.
		}
		m.Body = htmlText(rich)
	}
}

// Strip markup entirely. The resulting text is for a text node, never raw HTML.
func htmlText(source string) string {
	z := html.NewTokenizer(strings.NewReader(source))
	var b strings.Builder
	skip := ""
	for {
		token := z.Next()
		switch token {
		case html.ErrorToken:
			return strings.TrimSpace(b.String())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			tag, more := z.TagName()
			name := string(tag)
			if skip != "" {
				if name == skip && token == html.EndTagToken {
					skip = ""
				}
				continue
			}
			switch name {
			case "style", "script", "head", "title", "form", "iframe", "template", "object", "svg", "math":
				if token == html.StartTagToken {
					skip = name
				}
			case "img":
				for more {
					key, value, next := z.TagAttr()
					if string(key) == "alt" {
						b.Write(value)
						break
					}
					more = next
				}
			case "td", "th":
				if token == html.EndTagToken {
					b.WriteByte('\t')
				}
			case "br", "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
				b.WriteByte('\n')
			}
		case html.TextToken:
			if skip == "" {
				b.Write(z.Text())
			}
		}
	}
}

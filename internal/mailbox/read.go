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
	s, err := connect(ctx, a)
	if err != nil {
		return nil, err
	}
	defer s.close()
	f, err := s.open(key, true)
	if err != nil {
		return nil, err
	}
	if f.NumMessages == 0 {
		return []Message{}, nil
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
			return nil, errFolder
		}
		ids := result.AllUIDs()
		if len(ids) == 0 {
			return []Message{}, nil
		}
		set = imap.UIDSetNum(ids[max(0, len(ids)-limit):]...)
	}
	return s.fetch(f, set, false)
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
	items, err := s.fetch(f, imap.UIDSetNum(uid), true)
	if err != nil {
		return Message{}, err
	}
	if len(items) != 1 || items[0].ID != id {
		return Message{}, errStale
	}
	return items[0], nil
}

func (s *session) fetch(f folder, set imap.NumSet, full bool) ([]Message, error) {
	size := int64(previewBytes)
	if full {
		size = readBytes
	}
	section := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: size}}
	rows, err := s.Fetch(set, &imap.FetchOptions{
		UID: true, Flags: true, Envelope: true, InternalDate: true, RFC822Size: true,
		BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return nil, errors.New("读取邮件失败，请刷新后重试")
	}
	slices.SortFunc(rows, func(a, b *imapclient.FetchMessageBuffer) int {
		return cmp.Compare(b.SeqNum, a.SeqNum)
	})
	out := make([]Message, 0, len(rows))
	for _, row := range rows {
		e := row.Envelope
		if row.UID == 0 || e == nil || slices.Contains(row.Flags, imap.FlagDeleted) {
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
		raw := row.FindBodySection(section)
		if full {
			m.parseContent(raw, true)
			if f.key != "drafts" || !isOwnDraft(e.MessageID) {
				m.Markdown = ""
			}
			m.Preview = preview(m.Body)
			if row.RFC822Size > int64(len(raw)) {
				m.Warning = "邮件内容不完整，请在原邮箱查看完整正文和附件"
			}
		} else {
			m.Preview = preview(plainBody(raw))
		}
		out = append(out, m)
	}
	return out, nil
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

func plainBody(raw []byte) string {
	var m Message
	m.parseContent(raw, false)
	return m.Body
}

func (m *Message) parseContent(raw []byte, full bool) {
	reader, _ := mail.CreateReader(bytes.NewReader(raw))
	if reader == nil {
		m.Warning = "邮件内容无法解析，请在原邮箱查看"
		return
	}
	defer reader.Close()
	fallback := ""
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
		if h, ok := p.Header.(*mail.AttachmentHeader); ok && full {
			// Some providers drop Content-Disposition from related images.
			// The original Markdown already contains the editable image.
			cid := strings.Trim(h.Get("Content-ID"), "<> \t")
			if strings.HasPrefix(cid, imageCIDPrefix) && strings.HasSuffix(cid, "@omnimail.local") {
				continue
			}
			name, _ := h.Filename()
			name = path.Base(strings.ReplaceAll(name, "\\", "/"))
			if !validName(name) {
				name = "附件"
			}
			data, err := io.ReadAll(io.LimitReader(p.Body, left+1))
			if err != nil || int64(len(data)) > left {
				m.Warning = "附件超过 5 MB 或内容不完整，请在原邮箱查看"
				continue
			}
			left -= int64(len(data))
			m.Attachments = append(m.Attachments, Attachment{Name: name, Data: base64.StdEncoding.EncodeToString(data)})
			continue
		}
		h, ok := p.Header.(*mail.InlineHeader)
		if !ok {
			continue
		}
		kind, _, _ := h.ContentType()
		if kind != "text/plain" && kind != "text/html" && kind != "text/markdown" {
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
			if fallback == "" && m.Body == "" {
				fallback = htmlText(txt)
			}
		}
	}
	if m.Body == "" && !strings.Contains(m.Markdown, "data:image/") {
		m.Body = m.Markdown
	}
	if m.Body == "" {
		m.Body = fallback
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
			tag, _ := z.TagName()
			name := string(tag)
			if skip != "" {
				if name == skip && token == html.EndTagToken {
					skip = ""
				}
				continue
			}
			switch name {
			case "style", "script", "head", "title":
				if token == html.StartTagToken {
					skip = name
				}
			case "br", "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3":
				b.WriteByte('\n')
			}
		case html.TextToken:
			if skip == "" {
				b.Write(z.Text())
			}
		}
	}
}

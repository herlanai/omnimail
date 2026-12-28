package mailbox

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	stdmail "net/mail"
	"strings"

	"github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"
)

const attachmentBytes = 5 << 20

var (
	errFormat     = errors.New("无法生成邮件，请检查邮件内容和收件人")
	errAttachment = errors.New("附件名称或数据无效，或附件合计超过 5 MB")
)

// ExportEML rebuilds the readable copy from the cached message, including
// attachments. Only sanitized HTML may be included in a downloaded file.
func ExportEML(m Message, messageID string) ([]byte, error) {
	if m.RichBody == "" && m.HTML != "" {
		m.RichBody = SafeHTML(m.HTML)
	}
	m.HTML = m.RichBody
	if m.Body == "" && m.HTML == "" && m.Preview != "" {
		return nil, errFormat
	}
	return encodeDraft(m, messageID)
}

func encodeDraft(m Message, messageID string) ([]byte, error) {
	raw, _, err := encodeMessage(m, messageID, false)
	return raw, err
}

// The SMTP envelope includes Bcc. Its wire message never does. Private IMAP
// copies retain Bcc and drafts also include the original Markdown source.
func encodeMessage(m Message, messageID string, wire bool) ([]byte, []string, error) {
	for _, field := range []string{m.From, m.FromName, m.To, m.Cc, m.Bcc, m.Subject} {
		if strings.ContainsAny(field, "\x00\r\n") {
			return nil, nil, errors.New("邮件地址、姓名和主题不能包含换行符")
		}
	}
	from, err := stdmail.ParseAddress(m.From)
	if err != nil || from.Address != m.From || strings.ContainsAny(m.From, "<> \t") {
		return nil, nil, errors.New("发件邮箱地址无效")
	}
	if len(m.Body) > 1<<20 || len(m.HTML) > 2<<20 || len(m.Markdown) > 2<<20 || len(m.Subject) > 4096 ||
		len(m.FromName) > 1024 || len(m.To)+len(m.Cc)+len(m.Bcc) > 16384 {
		return nil, nil, errors.New("邮件过长，请缩短正文、主题或收件人列表")
	}
	from.Name = m.FromName
	var h mail.Header
	h.SetAddressList("From", []*stdmail.Address{from})
	var recipients []string
	seen := make(map[string]bool)
	for _, entry := range []struct{ key, value string }{{"To", m.To}, {"Cc", m.Cc}, {"Bcc", m.Bcc}} {
		if strings.TrimSpace(entry.value) == "" {
			continue
		}
		list, err := stdmail.ParseAddressList(strings.NewReplacer("，", ",", "；", ",", ";", ",").Replace(entry.value))
		if err != nil || len(list) == 0 {
			return nil, nil, errors.New("请检查收件人、抄送和密送邮箱地址")
		}
		for _, addr := range list {
			if strings.ContainsAny(addr.Address, "<> \t\r\n\x00") {
				return nil, nil, errors.New("收件邮箱地址无效")
			}
			key := strings.ToLower(addr.Address)
			if !seen[key] {
				recipients = append(recipients, addr.Address)
				seen[key] = true
			}
		}
		if entry.key != "Bcc" || !wire {
			h.SetAddressList(entry.key, list)
		}
	}
	if wire && len(recipients) == 0 {
		return nil, nil, errors.New("请先填写收件人邮箱地址")
	}
	h.SetSubject(m.Subject)
	h.SetDate(m.Date)
	h.SetMessageID(messageID)
	if wire || m.Folder != "drafts" {
		m.Markdown = ""
	}
	html, images, err := embedImages(m.HTML)
	if err != nil {
		return nil, nil, err
	}
	m.HTML = html
	var buf bytes.Buffer
	if err := writeBody(&buf, h, m, images); err != nil {
		if errors.Is(err, errAttachment) {
			return nil, nil, err
		}
		return nil, nil, errFormat
	}
	if buf.Len() > readBytes {
		return nil, nil, errors.New("邮件内容过大，请减少正文或附件")
	}
	return buf.Bytes(), recipients, nil
}

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && name != "." && name != ".." && len(name) <= 512 && !strings.ContainsAny(name, "/\\\r\n\x00")
}

func textPart(h *message.Header, kind string) {
	h.SetContentType(kind, map[string]string{"charset": "utf-8"})
	h.Set("Content-Transfer-Encoding", "quoted-printable")
}

// Normal attachments sit beside the body in multipart/mixed. Related images
// belong only to the HTML alternative, so plain-text clients can skip them.
func writeBody(buf *bytes.Buffer, h mail.Header, m Message, images []inlineImage) error {
	plain := m.HTML == "" && m.Markdown == ""
	body := &h.Header
	if len(m.Attachments) != 0 {
		h.SetContentType("multipart/mixed", nil)
		body = &message.Header{}
	}
	if plain {
		textPart(body, "text/plain")
	} else {
		body.SetContentType("multipart/alternative", nil)
	}
	root, err := message.CreateWriter(buf, h.Header)
	if err != nil {
		return err
	}
	w := root
	if len(m.Attachments) > 0 {
		w, err = root.CreatePart(*body)
		if err != nil {
			return err
		}
	}
	if plain {
		if _, err = io.WriteString(w, m.Body); err != nil {
			return err
		}
	} else if err = writeAlternatives(w, m, images); err != nil {
		return err
	}
	if err = w.Close(); err != nil || w == root {
		return err
	}
	left := attachmentBytes
	for _, file := range m.Attachments {
		if len(file.Data) > base64.StdEncoding.EncodedLen(left) || !validName(file.Name) {
			return errAttachment
		}
		data, err := base64.StdEncoding.DecodeString(file.Data)
		if err != nil || len(data) > left {
			return errAttachment
		}
		left -= len(data)
		var header mail.AttachmentHeader
		header.SetContentType("application/octet-stream", nil)
		header.SetFilename(file.Name)
		header.Set("Content-Transfer-Encoding", "base64")
		if err = writePart(root, header.Header, data); err != nil {
			return err
		}
	}
	return root.Close()
}

func writeAlternatives(w *message.Writer, m Message, images []inlineImage) error {
	for _, p := range []struct{ kind, content string }{{"text/plain", m.Body}, {"text/markdown", m.Markdown}} {
		if p.content == "" && p.kind != "text/plain" {
			continue
		}
		var h message.Header
		textPart(&h, p.kind)
		if err := writePart(w, h, []byte(p.content)); err != nil {
			return err
		}
	}
	if m.HTML == "" {
		return nil
	}
	var h message.Header
	textPart(&h, "text/html")
	if len(images) == 0 {
		return writePart(w, h, []byte(m.HTML))
	}
	var group message.Header
	group.SetContentType("multipart/related", map[string]string{"type": "text/html"})
	related, err := w.CreatePart(group)
	if err != nil {
		return err
	}
	if err = writePart(related, h, []byte(m.HTML)); err != nil {
		return err
	}
	for _, img := range images {
		var header message.Header
		header.SetContentType(img.kind, nil)
		header.Set("Content-ID", "<"+img.contentID+">")
		header.SetContentDisposition("inline", map[string]string{"filename": "image." + strings.TrimPrefix(img.kind, "image/")})
		header.Set("Content-Transfer-Encoding", "base64")
		if err = writePart(related, header, img.data); err != nil {
			return err
		}
	}
	return related.Close()
}

func writePart(parent *message.Writer, h message.Header, data []byte) error {
	part, err := parent.CreatePart(h)
	if err != nil {
		return err
	}
	if _, err = part.Write(data); err != nil {
		return err
	}
	return part.Close()
}

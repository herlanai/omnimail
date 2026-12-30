package mailbox

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestCalendarMIME(t *testing.T) {
	const calendar = "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nDTSTART:20270102T090000Z\r\nSUMMARY:Meeting\r\nEND:VEVENT\r\nEND:VCALENDAR"
	const header = "From: sender@example.org\r\nContent-Type: multipart/alternative; boundary=mail\r\n\r\n" +
		"--mail\r\nContent-Type: text/plain\r\n\r\nSee you!\r\n"
	const inline = "--mail\r\nContent-Type: text/calendar; method=REQUEST; charset=UTF-8\r\n\r\n" + calendar + "\r\n"
	const file = "--mail\r\nContent-Type: text/calendar\r\nContent-Disposition: attachment\r\n\r\n" + calendar + "\r\n"
	for _, part := range []string{inline, file, inline + file} {
		raw := []byte(header + part + "--mail--\r\n")
		var m, pop Message
		m.parseContent(raw, true)
		pop.parsePOP(raw)
		for _, msg := range []Message{m, pop} {
			if msg.Body != "See you!" || msg.Warning != "" || len(msg.Attachments) != 1 ||
				msg.Attachments[0] != (Attachment{Name: "invite.ics", Data: base64.StdEncoding.EncodeToString([]byte(calendar))}) {
				t.Fatalf("wanted one accessible invitation and unchanged plain text, got %+v", msg)
			}
		}
		if preview := parsePreview(raw); len(preview.Attachments) != 0 || preview.Body != "See you!" {
			t.Errorf("preview parsed an attachment: %+v", preview)
		}
	}
	var m Message
	m.parseContent([]byte(header+inline+strings.Repeat("x", 72<<10)+"\r\n--mail--\r\n"), true)
	if len(m.Attachments) != 0 || m.Warning != "" || m.Body != "See you!" {
		t.Fatal("oversized inline calendar affected the message")
	}
}

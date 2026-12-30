package mailbox

import (
	"io"
	"log"
	"net"
	"strings"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-imap/responses"
	"github.com/emersion/go-message/charset"
)

// Keep v1's extension command API confined to the read-only Gmail session.
// The regular v2 client has no X-GM-RAW search key.
type gmailWire struct {
	client          *client.Client
	validity, count uint32
}

func init() {
	// Match subjects decoded by the POP reader, including older GBK mail.
	// The v1 client only exposes a package-wide charset hook.
	imap.CharsetReader = charset.Reader
}

// The caller supplies a verified TLS connection and owns its lifetime.
// Do not forward server text (which can include mailbox details) to the UI.
func openGmail(a Account, conn net.Conn) (gmailReader, error) {
	c, err := client.New(conn)
	if err != nil {
		return nil, errGmailCategories
	}
	c.ErrorLog = log.New(io.Discard, "", 0)
	if err := c.Login(a.Username, a.Password); err != nil {
		return nil, errGmailCategories
	}
	if ok, err := c.Support("X-GM-EXT-1"); err != nil || !ok {
		return nil, errGmailCategories
	}
	box, err := c.Select("INBOX", true) // EXAMINE, never SELECT
	if err != nil || box.UidValidity == 0 {
		return nil, errGmailCategories
	}
	return &gmailWire{client: c, validity: box.UidValidity, count: box.Messages}, nil
}

func (g *gmailWire) Status() (validity, count uint32) {
	return g.validity, g.count
}

func (g *gmailWire) search(args ...any) ([]uint32, error) {
	var result responses.Search
	status, err := g.client.Execute(&imap.Command{Name: "UID SEARCH", Arguments: args}, &result)
	// An empty "* SEARCH" yields a non-nil slice. A missing response must
	// not be interpreted as Gmail removing the category from every message.
	if err != nil || status.Err() != nil || result.Ids == nil {
		return nil, errGmailCategories
	}
	for _, uid := range result.Ids {
		if uid == 0 {
			return nil, errGmailCategories
		}
	}
	return result.Ids, nil
}

func (g *gmailWire) Recent(first, last uint32) ([]uint32, error) {
	if first == 0 || first > last || last > g.count {
		return nil, errGmailCategories
	}
	var seq imap.SeqSet
	seq.AddRange(first, last)
	return g.search(&seq, imap.RawString("UNDELETED"))
}

func (g *gmailWire) Category(firstUID, lastUID uint32, category string) ([]uint32, error) {
	if firstUID == 0 || firstUID > lastUID {
		return nil, errGmailCategories
	}
	switch category {
	case "promotions", "social", "updates":
	default:
		return nil, errGmailCategories
	}
	var uids imap.SeqSet
	uids.AddRange(firstUID, lastUID)
	return g.search(imap.RawString("UID"), &uids, imap.RawString("UNDELETED"), imap.RawString("X-GM-RAW"), "category:"+category)
}

func (g *gmailWire) Envelopes(uids []uint32) (map[uint32]Message, error) {
	out := make(map[uint32]Message, len(uids))
	if len(uids) == 0 {
		return out, nil
	}
	var set imap.SeqSet
	for _, uid := range uids {
		if uid == 0 { // Zero denotes * in IMAP sequence sets.
			return nil, errGmailCategories
		}
		set.AddNum(uid)
	}
	rows := make(chan *imap.Message)
	done := make(chan error, 1)
	go func() {
		done <- g.client.UidFetch(&set, []imap.FetchItem{imap.FetchUid, imap.FetchEnvelope}, rows)
	}()
	for row := range rows {
		e := row.Envelope
		if e == nil { // An unsolicited flag update can share a requested UID.
			continue
		}
		id := strings.TrimSpace(e.MessageId)
		if strings.HasPrefix(id, "<") && strings.HasSuffix(id, ">") {
			id = id[1 : len(id)-1]
		}
		m := Message{HeaderID: headerID(id), Date: e.Date, Subject: e.Subject}
		if len(e.From) > 0 {
			m.From = e.From[0].Address()
		}
		out[row.Uid] = m
	}
	if err := <-done; err != nil {
		return nil, errGmailCategories
	}
	return out, nil
}

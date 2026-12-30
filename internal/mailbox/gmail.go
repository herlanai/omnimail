package mailbox

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Use only Gmail's own incoming endpoints. An address or SMTP hostname
// alone says nothing about who should receive the incoming credential.
func (a Account) SupportsGmailCategories() bool {
	if a.IncomingStartTLS {
		return false
	}
	switch a.Protocol {
	case "pop3":
		return (a.Port == 0 || a.Port == 995) && (strings.EqualFold(a.Host, "pop.gmail.com") || strings.EqualFold(a.Host, "pop.googlemail.com"))
	case "", "imap":
		return (a.Port == 0 || a.Port == 993) && (strings.EqualFold(a.Host, "imap.gmail.com") || strings.EqualFold(a.Host, "imap.googlemail.com"))
	}
	return false
}

type gmailReader interface {
	Status() (validity, count uint32)
	Recent(first, last uint32) ([]uint32, error)
	Category(firstUID, lastUID uint32, category string) ([]uint32, error)
	Envelopes(uids []uint32) (map[uint32]Message, error)
}

// GmailMatch is local metadata for an existing message, never a new delivery.
// POP UIDLs and IMAP UIDs belong to different namespaces.
type GmailMatch struct {
	Category      string
	UID, Validity uint32
}

var errGmailCategories = errors.New("无法读取 Gmail 分类")

func (a Account) gmailIMAP() (Account, error) {
	if !a.SupportsGmailCategories() {
		return Account{}, errGmailCategories
	}
	if a.Protocol == "pop3" {
		a.Host = "imap.gmail.com"
		if len(a.Username) >= 7 && strings.EqualFold(a.Username[:7], "recent:") {
			a.Username = a.Username[7:]
		}
	}
	a.Protocol, a.Port = "imap", 993
	err := a.prepareIncoming()
	return a, err
}

// GmailCategories uses a separate read-only session. This also lets an
// existing POP account keep its local drafts, UIDLs and read flags intact.
func GmailCategories(ctx context.Context, a Account, messages []Message, validity uint32) (map[string]GmailMatch, error) {
	server, err := a.gmailIMAP()
	if err != nil {
		return nil, err
	}
	conn, closeConn, err := server.dialIncoming(ctx, 18*time.Second)
	if err != nil {
		return nil, errGmailCategories
	}
	defer closeConn()
	reader, err := openGmail(server, conn)
	if err != nil {
		return nil, errGmailCategories
	}
	return gmailCategories(reader, a.Protocol == "pop3", messages, validity)
}

func gmailCategories(reader gmailReader, pop bool, messages []Message, expected uint32) (map[string]GmailMatch, error) {
	validity, count := reader.Status()
	if validity == 0 || !pop && validity != expected {
		return nil, errGmailCategories
	}
	ids := make(map[uint32]string)
	if pop {
		var err error
		ids, err = gmailPOPIDs(reader, messages, validity, count)
		if err != nil {
			return nil, err
		}
	} else {
		// These are the rows just returned by EXAMINE on the same INBOX.
		for _, m := range messages {
			if uid, ok := InboxUID(m.ID); ok && m.Folder == "inbox" {
				ids[uid] = m.ID
			}
		}
	}
	matches := make(map[string]GmailMatch, len(ids))
	if len(ids) == 0 {
		return matches, nil
	}
	first, last := ^uint32(0), uint32(0)
	for uid, id := range ids {
		first, last = min(first, uid), max(last, uid)
		match := GmailMatch{Category: "inbox"}
		if pop {
			match.UID, match.Validity = uid, validity
		}
		matches[id] = match
	}
	// Publish the three searches together. A server error must not erase
	// a previously successful classification or turn it into "inbox".
	for _, category := range []string{"promotions", "social", "updates"} {
		uids, err := reader.Category(first, last, category)
		if err != nil {
			return nil, errGmailCategories
		}
		for _, uid := range uids {
			id, ok := ids[uid]
			if !ok {
				continue
			}
			match := matches[id]
			if match.Category != "inbox" && match.Category != category {
				return nil, errGmailCategories
			}
			match.Category = category
			matches[id] = match
		}
	}
	return matches, nil
}

// POP messages from before Message-ID indexing can only be linked when
// both mailboxes have a single exact sender, subject and date match.
type gmailEnvelope struct {
	from, subject string
	date          int64
}

func gmailKey(m Message) gmailEnvelope {
	if m.From == "" || m.Subject == "" || m.Date.IsZero() {
		return gmailEnvelope{}
	}
	return gmailEnvelope{m.From, m.Subject, m.Date.Unix()}
}

func gmailPOPIDs(reader gmailReader, messages []Message, validity, count uint32) (map[uint32]string, error) {
	ids := make(map[uint32]string)
	if count == 0 || len(messages) == 0 {
		return ids, nil
	}
	// Bound initial backfill even if the remote INBOX contains years of mail.
	window := min(count, 2000, uint32(max(100, len(messages))))
	uids, err := reader.Recent(count-window+1, count)
	if err != nil || len(uids) > int(window) {
		return nil, errGmailCategories
	}
	present := make(map[uint32]bool, len(uids))
	for _, uid := range uids {
		if uid == 0 || present[uid] {
			return nil, errGmailCategories
		}
		present[uid] = true
	}
	byHeader := make(map[string]string)
	legacy := make(map[gmailEnvelope]string)
	for _, m := range messages {
		if m.Folder != "inbox" || !IsPOPID(m.ID) {
			continue
		}
		if m.GmailValidity == validity && m.GmailUID != 0 {
			// The original may have been archived or fallen outside the
			// window. A different UID cannot identify this same delivery.
			if !present[m.GmailUID] {
				continue
			}
			if ids[m.GmailUID] != "" {
				return nil, errGmailCategories
			}
			ids[m.GmailUID] = m.ID
			continue
		}
		if m.HeaderID != "" {
			uniqueGmailKey(byHeader, m.HeaderID, m.ID)
		} else if key := gmailKey(m); key != (gmailEnvelope{}) {
			uniqueGmailKey(legacy, key, m.ID)
		}
	}
	if len(byHeader)+len(legacy) == 0 {
		return ids, nil
	}
	var missing []uint32
	for _, uid := range uids {
		if ids[uid] == "" {
			missing = append(missing, uid)
		}
	}
	resolved := make(map[string]uint32)
	for batch := range slices.Chunk(missing, 200) {
		rows, err := reader.Envelopes(batch)
		if err != nil {
			return nil, errGmailCategories
		}
		for _, uid := range batch {
			m, ok := rows[uid]
			if !ok {
				continue
			}
			id, found := byHeader[m.HeaderID]
			if !found {
				id = legacy[gmailKey(m)]
			}
			if id != "" {
				uniqueGmailKey(resolved, id, uid)
			}
		}
	}
	for id, uid := range resolved {
		if uid != 0 {
			ids[uid] = id
		}
	}
	return ids, nil
}

func uniqueGmailKey[K comparable, V comparable](index map[K]V, key K, value V) {
	if _, exists := index[key]; exists {
		var ambiguous V
		value = ambiguous
	}
	index[key] = value
}

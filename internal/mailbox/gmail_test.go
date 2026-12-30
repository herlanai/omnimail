package mailbox

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

func TestGmailCategoryAccounts(t *testing.T) {
	const email = "person@workspace.test"
	for _, tc := range []struct {
		account Account
		host    string
	}{
		{Account{Protocol: "pop3", Host: "pop.gmail.com", Port: 995, Username: "recent:" + email}, "imap.gmail.com"},
		{Account{Protocol: "pop3", Host: "POP.GOOGLEMAIL.COM", Username: "RECENT:" + email}, "imap.gmail.com"},
		{Account{Host: "imap.gmail.com"}, "imap.gmail.com"},
		{Account{Protocol: "imap", Host: "imap.googlemail.com", Port: 993}, "imap.googlemail.com"},
	} {
		a := tc.account
		a.Email, a.Password = email, "incoming"
		a.SMTPUsername, a.SMTPPassword = "sender", "outgoing"
		before := a
		got, err := a.gmailIMAP()
		if !a.SupportsGmailCategories() || err != nil || got.Protocol != "imap" || got.Host != tc.host ||
			got.Port != 993 || got.Username != email || got.Password != a.Password || got.IncomingStartTLS || a != before {
			t.Errorf("incorrect read-only IMAP configuration for %s: %v", a.Host, err)
		}
	}
	for _, a := range []Account{
		{Host: "imap.gmail.com.example.org"}, {Host: "imap.example.org", SMTPHost: "smtp.gmail.com"},
		{Host: "imap.gmail.com", IncomingStartTLS: true}, {Host: "imap.gmail.com", Port: 143},
		{Host: "imap.gmail.com", Protocol: "pop3"}, {Host: "pop.gmail.com", Protocol: "imap"},
		{Host: "pop.gmail.com", Protocol: "pop3", Port: 110}, {Host: "pop.gmail.com", Protocol: "pop3", IncomingStartTLS: true},
	} {
		a.Email, a.Password = "person@gmail.com", "incoming"
		if _, err := a.gmailIMAP(); err == nil || a.SupportsGmailCategories() {
			t.Errorf("unsupported incoming server %s:%d accepted", a.Host, a.Port)
		}
	}
}

type gmailFixture struct {
	validity, count   uint32
	recent, requested []uint32
	window, uidRange  [2]uint32
	rows              map[uint32]Message
	categories        map[string][]uint32
	queries           []string
	fail              string
}

func (g *gmailFixture) Status() (uint32, uint32) { return g.validity, g.count }

func (g *gmailFixture) Recent(first, last uint32) ([]uint32, error) {
	g.window = [2]uint32{first, last}
	return g.recent, nil
}

func (g *gmailFixture) Category(first, last uint32, category string) ([]uint32, error) {
	g.uidRange = [2]uint32{first, last}
	g.queries = append(g.queries, category)
	if g.fail == category {
		return nil, errors.New("interrupted search")
	}
	return g.categories[category], nil
}

func (g *gmailFixture) Envelopes(uids []uint32) (map[uint32]Message, error) {
	g.requested = append(g.requested, uids...)
	return g.rows, nil
}

func gmailPOPCopy(n int) Message {
	return Message{ID: fmt.Sprintf("pop-%064x", n), Folder: "inbox", From: "shop@example.org", Subject: "Order", Date: time.Unix(int64(n), 0)}
}

func TestGmailCategoryPOPCorrespondence(t *testing.T) {
	current, legacy, known, stale := gmailPOPCopy(1), gmailPOPCopy(2), gmailPOPCopy(3), gmailPOPCopy(4)
	current.HeaderID = headerID("order@example.org")
	known.GmailUID, known.GmailValidity = 20, 8
	stale.GmailUID, stale.GmailValidity = 25, 7
	remote := legacy
	remote.Date = remote.Date.In(time.FixedZone("UTC+8", 8*3600))
	remote.HeaderID = headerID("old@example.org")
	g := &gmailFixture{
		validity: 8, count: 260, recent: []uint32{10, 15, 20, 25, 30},
		rows: map[uint32]Message{
			10: {HeaderID: current.HeaderID}, 15: remote,
			25: {HeaderID: headerID("different@example.org")}, 30: stale,
		},
		categories: map[string][]uint32{"promotions": {15}, "social": {10, 25}, "updates": {30}},
	}
	got, err := gmailCategories(g, true, []Message{current, legacy, known, stale}, 0)
	want := map[string]GmailMatch{
		current.ID: {Category: "social", UID: 10, Validity: 8},
		legacy.ID:  {Category: "promotions", UID: 15, Validity: 8},
		known.ID:   {Category: "inbox", UID: 20, Validity: 8},
		stale.ID:   {Category: "updates", UID: 30, Validity: 8},
	}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("POP correspondence: %+v %v", got, err)
	}
	if g.window != [2]uint32{161, 260} || !slices.Equal(g.requested, []uint32{10, 15, 25, 30}) {
		t.Fatalf("wrong initial scan %v or repeated envelope request %v", g.window, g.requested)
	}
	// A previously matched UID can change categories without fetching headers again.
	g.requested, g.categories = nil, map[string][]uint32{"updates": {20}}
	got, err = gmailCategories(g, true, []Message{known}, 0)
	if err != nil || len(g.requested) != 0 || got[known.ID].Category != "updates" {
		t.Fatal("cached POP identity was not reused")
	}
	// The identical envelope of another delivery is not a replacement
	// for a UID that is no longer in the scoped INBOX.
	g.recent, g.rows = []uint32{77}, map[uint32]Message{77: known}
	got, err = gmailCategories(g, true, []Message{known}, 0)
	if err != nil || len(g.requested) != 0 || len(got) != 0 {
		t.Fatal("rebound a previously matched POP copy to another Gmail UID")
	}
}

func TestGmailCategoryPOPAmbiguous(t *testing.T) {
	legacy, current := gmailPOPCopy(1), gmailPOPCopy(2)
	current.HeaderID = headerID("receipt@example.org")
	otherLegacy, otherCurrent := legacy, current
	otherLegacy.ID, otherCurrent.ID = gmailPOPCopy(3).ID, gmailPOPCopy(4).ID
	for _, tc := range []struct {
		name          string
		local, remote []Message
	}{
		{"duplicate local envelope", []Message{legacy, otherLegacy}, []Message{legacy}},
		{"duplicate remote envelope", []Message{legacy}, []Message{legacy, otherLegacy}},
		{"duplicate local Message-ID", []Message{current, otherCurrent}, []Message{current}},
		{"duplicate remote Message-ID", []Message{current}, []Message{current, otherCurrent}},
		{"different Message-ID", []Message{current}, []Message{{From: current.From, Subject: current.Subject, Date: current.Date, HeaderID: "other"}}},
		{"different sender", []Message{legacy}, []Message{{From: "elsewhere@example.org", Subject: legacy.Subject, Date: legacy.Date}}},
		{"different subject", []Message{legacy}, []Message{{From: legacy.From, Subject: "Another order", Date: legacy.Date}}},
		{"different date", []Message{legacy}, []Message{{From: legacy.From, Subject: legacy.Subject, Date: legacy.Date.Add(time.Second)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &gmailFixture{validity: 5, count: uint32(len(tc.remote)), rows: map[uint32]Message{}}
			for i, msg := range tc.remote {
				uid := uint32(i + 1)
				g.recent = append(g.recent, uid)
				g.rows[uid] = msg
			}
			got, err := gmailCategories(g, true, tc.local, 0)
			if err != nil || len(got) != 0 || len(g.queries) != 0 {
				t.Fatalf("uncertain POP mapping: %+v %v", got, err)
			}
		})
	}
}

func TestGmailCategoryIMAPSnapshot(t *testing.T) {
	var rows []Message
	for _, uid := range []int{7, 13, 42, 65, 100} {
		rows = append(rows, Message{ID: fmt.Sprintf("imap-%d-%032x", uid, uid), Folder: "inbox"})
	}
	rows[4].Folder = "sent"
	g := &gmailFixture{validity: 17, count: 8, categories: map[string][]uint32{
		"promotions": {7, 8}, "social": {13}, "updates": {42, 100},
	}}
	got, err := gmailCategories(g, false, rows, 17)
	want := map[string]GmailMatch{
		rows[0].ID: {Category: "promotions"}, rows[1].ID: {Category: "social"},
		rows[2].ID: {Category: "updates"}, rows[3].ID: {Category: "inbox"},
	}
	if err != nil || !maps.Equal(got, want) || len(g.requested) != 0 || g.uidRange != [2]uint32{7, 65} ||
		!slices.Equal(g.queries, []string{"promotions", "social", "updates"}) {
		t.Fatalf("unexpected IMAP match: %+v %v", got, err)
	}
	for _, fail := range []string{"promotions", "social", "updates"} {
		g.fail = fail
		if partial, err := gmailCategories(g, false, rows, 17); err == nil || partial != nil {
			t.Errorf("failed %s search published partial matches", fail)
		}
	}
	g.fail = ""
	g.categories["updates"] = []uint32{7}
	if partial, err := gmailCategories(g, false, rows, 17); err == nil || partial != nil {
		t.Fatal("conflicting classifications accepted")
	}
	g.queries = nil
	if partial, err := gmailCategories(g, false, rows, 18); err == nil || partial != nil || len(g.queries) > 0 {
		t.Fatal("IMAP UIDVALIDITY change did not invalidate the scan")
	}
}

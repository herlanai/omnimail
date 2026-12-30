package mailbox

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

const meetingHeaders = "Message-ID: <latest@example.org>\r\n" +
	"References: <first@example.org>\r\n <second@example.org> <change@example.org>\r\n" +
	"In-Reply-To: <change@example.org>\r\n\r\n"

func TestThreadHeadersPOP(t *testing.T) {
	var m, parent Message
	parent.parsePOP([]byte("Message-ID: <change@example.org>\r\n\r\nMoved from Tuesday to Thursday at 4."))
	m.parsePOP([]byte(meetingHeaders + "Thanks!"))
	want := []string{headerID("first@example.org"), headerID("second@example.org"), parent.HeaderID}
	if parent.HeaderID == "" || m.HeaderID == parent.HeaderID || !slices.Equal(m.ParentIDs, want) {
		t.Fatalf("incorrect POP ancestors: %+v", m)
	}
	raw, err := json.Marshal(m)
	if err != nil || strings.Contains(string(raw), "example.org") {
		t.Fatalf("unexpected raw header values in message: %s (%v)", raw, err)
	}

	var unrelated Message
	unrelated.parsePOP([]byte("Message-ID: invalid\r\nIn-Reply-To: invalid\r\n\r\n" + meetingHeaders))
	if unrelated.HeaderID != "" || len(unrelated.ParentIDs) != 0 {
		t.Fatal("inferred a relationship from invalid headers or a body")
	}
}

func TestThreadHeadersBounded(t *testing.T) {
	var refs []string
	for i := range maxParents + 5 {
		refs = append(refs, fmt.Sprintf("%d@example.org", i))
	}
	self := "self@example.org"
	got := parentIDs(headerID(self), refs, []string{self, refs[0], refs[0]})
	want := append(slices.Clone(refs[len(refs)-maxParents+1:]), refs[0])
	for i, id := range want {
		want[i] = headerID(id)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("wrong ancestor order or count: %v", got)
	}
}

func TestThreadHeadersIMAP(t *testing.T) {
	a, user, _ := testServer(t, true)
	if _, err := user.Append("INBOX", strings.NewReader(meetingHeaders+strings.Repeat("x", previewBytes)), &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	list := func(known map[string]Message) Message {
		t.Helper()
		items, err := ListCached(t.Context(), a, "inbox", 1, known)
		if err != nil || len(items) != 1 {
			t.Fatalf("IMAP list: %v, %d items", err, len(items))
		}
		return items[0]
	}
	first := list(nil)
	if first.Full || first.Body != "" || first.HeaderID != headerID("latest@example.org") || len(first.ParentIDs) != 3 {
		t.Fatalf("missing preview metadata: %+v", first)
	}
	full, err := Read(t.Context(), a, "inbox", first.ID)
	if err != nil || !full.Full || full.HeaderID != first.HeaderID || !slices.Equal(full.ParentIDs, first.ParentIDs) {
		t.Fatalf("incorrect full metadata: %v, %v", err, full.ParentIDs)
	}
	cached := list(map[string]Message{first.ID: full})
	if cached.HeaderID != full.HeaderID || !slices.Equal(cached.ParentIDs, full.ParentIDs) {
		t.Fatal("cached envelope refresh lost References")
	}
	legacy := list(map[string]Message{first.ID: {ID: first.ID}})
	if legacy.HeaderID != full.HeaderID || !slices.Equal(legacy.ParentIDs, []string{headerID("change@example.org")}) {
		t.Fatal("missing Message-ID or In-Reply-To from IMAP envelope")
	}
}

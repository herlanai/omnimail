package mailbox

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
)

func TestListCachedFetchesOnlyMissingBodies(t *testing.T) {
	type request struct {
		uid  bool
		set  string
		peek bool
		size int64
	}
	bodies := make(chan request, 12)
	a, user, _ := testIMAP(t, true, false, false, func(ids imap.NumSet, opts *imap.FetchOptions) {
		_, uid := ids.(imap.UIDSet)
		for _, section := range opts.BodySection {
			r := request{uid: uid, set: ids.String(), peek: section.Peek}
			if section.Partial != nil {
				r.size = section.Partial.Size
			}
			bodies <- r
		}
	})
	appendMail := func(subject, body string) {
		t.Helper()
		raw := "From: User <sender@example.org>\r\nSubject: " + subject + "\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n" + body
		if _, err := user.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	expectRequest := func(uid bool, set string, size int64) {
		t.Helper()
		if len(bodies) != 1 {
			t.Fatalf("got %d body requests, want 1", len(bodies))
		}
		if got := <-bodies; got != (request{uid, set, true, size}) {
			t.Fatalf("unexpected body request: %+v", got)
		}
	}
	ctx := t.Context()
	appendMail("small", "<strong>Ready</strong><script>secret</script>")
	appendMail("large", "<p>Start</p>"+strings.Repeat("z", previewBytes))
	first, err := ListCached(ctx, a, "inbox", 30, nil)
	if err != nil || len(first) != 2 {
		t.Fatalf("first page: %v (%d items)", err, len(first))
	}
	expectRequest(false, "1:2", previewBytes)
	large, small := first[0], first[1]
	if large.Full || large.Body != "" || large.RichBody != "" || !strings.HasPrefix(large.Preview, "Start") {
		t.Fatal("partial preview was treated as a full body")
	}
	if !small.Full || small.RichBody != "<strong>Ready</strong>" || small.HTML != "" || small.Body != "Ready" || !small.Unread {
		t.Fatalf("small message not cached correctly: %+v", small)
	}
	raw, _ := json.Marshal(small)
	if strings.Contains(strings.ToLower(string(raw)), `"full"`) {
		t.Fatal("private cache marker leaked")
	}
	known := map[string]Message{small.ID: small, large.ID: large}
	for _, action := range []string{"read", "star"} {
		if err := Action(ctx, a, "inbox", small.ID, action); err != nil {
			t.Fatal(err)
		}
	}
	again, err := ListCached(ctx, a, "inbox", 30, known)
	if err != nil || len(again) != 2 || len(bodies) != 0 {
		t.Fatalf("cache hit fetched %d bodies: %v", len(bodies), err)
	}
	if m := again[1]; m.Preview != small.Preview || m.ID != small.ID || m.Full || m.Body != "" || m.RichBody != "" || m.Unread || !m.Starred || !known[m.ID].Unread {
		t.Fatalf("cached preview or refreshed flags incorrect: %+v", m)
	}
	appendMail("new", "<p>New</p>")
	appendMail("newer", "<p>Newer</p>")
	next, err := ListCached(ctx, a, "inbox", 30, known)
	if err != nil || len(next) != 4 || next[0].Body != "Newer" || next[1].Body != "New" || !next[0].Full || !next[1].Full || next[2].Preview != large.Preview {
		t.Fatalf("incorrect incremental page: %v %+v", err, next)
	}
	expectRequest(true, "3:4", previewBytes)
	other := a
	other.Email = "other@example.org"
	if got, err := ListCached(ctx, other, "inbox", 30, known); err != nil || len(got) != 4 || got[3].ID == small.ID || !got[3].Full {
		t.Fatal("reused previews outside their account")
	}
	expectRequest(true, "1:4", previewBytes)
	if m, err := Read(ctx, a, "inbox", large.ID); err != nil || !m.Full || len(m.Body) < previewBytes || m.HTML != "" || !strings.HasPrefix(m.RichBody, "<p>Start</p>") {
		t.Fatalf("detail unavailable: %v", err)
	}
	expectRequest(true, "2", readBytes)
	if items, err := List(ctx, a, "inbox", 1); err != nil || len(items) != 1 || items[0].Full || items[0].Body != "" || items[0].RichBody != "" {
		t.Fatal("legacy List returned detail content")
	}
}

func TestListWithRetainedRechecksOlderInboxMessages(t *testing.T) {
	ctx := t.Context()
	bodies := make(chan string, 8)
	a, user, _ := testIMAP(t, true, true, false, func(ids imap.NumSet, opts *imap.FetchOptions) {
		if len(opts.BodySection) > 0 {
			bodies <- ids.String()
		}
	})
	for _, subject := range []string{"filed", "ordinary", "changed"} {
		seedMessage(t, user, "INBOX", subject)
	}
	first, err := ListCached(ctx, a, "inbox", 3, nil)
	if err != nil || len(first) != 3 || len(bodies) != 1 {
		t.Fatalf("initial sync: %v (%d items, %d body requests)", err, len(first), len(bodies))
	}
	<-bodies
	changed, ordinary, filed := first[0], first[1], first[2]
	// Simulate a stale assignment with a matching UID but a different identity.
	changed.ID = "imap-3-" + strings.Repeat("0", 32)
	known := map[string]Message{filed.ID: filed, ordinary.ID: ordinary, changed.ID: changed}
	retained := map[string]bool{filed.ID: true, changed.ID: true}
	if err := Action(ctx, a, "inbox", filed.ID, "read"); err != nil {
		t.Fatal(err)
	}
	seedMessage(t, user, "INBOX", "latest")
	rows, cursor, err := ListWithRetained(ctx, a, "inbox", 1, known, retained)
	if err != nil || len(rows) != 2 || cursor.UID != 4 || rows[0].Subject != "latest" {
		t.Fatalf("expected latest message plus valid retained row, got %+v, cursor %+v: %v", rows, cursor, err)
	}
	if m := rows[1]; m.ID != filed.ID || m.Unread || m.Preview != filed.Preview || m.Full || m.Body != "" {
		t.Fatalf("retained row lost its cached preview or used stale flags: %+v", m)
	}
	if len(bodies) != 1 || <-bodies != "4" {
		t.Fatal("only the newest message should require a body fetch")
	}

	// A server-side move removes the original UID even if it remains pinned
	// to a local folder and its body is still cached.
	known[rows[0].ID] = rows[0]
	if err := Action(ctx, a, "inbox", filed.ID, "trash"); err != nil {
		t.Fatal(err)
	}
	rows, _, err = ListWithRetained(ctx, a, "inbox", 1, known, retained)
	if err != nil || len(rows) != 1 || rows[0].Subject != "latest" || len(bodies) != 0 {
		t.Fatalf("deleted or stale assignment survived refresh: %+v, %v (%d body requests)", rows, err, len(bodies))
	}
}

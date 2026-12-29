package service

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func createMailFolder(t *testing.T, s *Service, email, name string) string {
	t.Helper()
	result := s.Folder(t.Context(), FolderInput{Email: email, Action: "create", Name: name})
	if result.Error != "" || !strings.HasPrefix(result.ID, "custom-") {
		t.Fatalf("create folder: %+v", result)
	}
	return result.ID
}

func TestCustomFolderLifecycle(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	folder := createMailFolder(t, s, personal, "Projects")
	for _, name := range []string{"  ", " projects ", strings.Repeat("长", 49)} {
		if result := s.Folder(ctx, FolderInput{Email: personal, Action: "create", Name: name}); result.Error == "" {
			t.Errorf("accepted invalid or duplicate name %q", name)
		}
	}
	if result := s.Folder(ctx, FolderInput{Email: work, Action: "delete", Folder: folder}); result.Error == "" {
		t.Fatal("another account deleted a folder")
	}
	// Both accounts have the same message ID but only one owns the destination.
	m := imapFixture(personal, "shared")
	m.Subject, m.Starred = "Flash sale", true
	for _, owner := range []string{personal, work} {
		if err := s.changeMail(owner, []mailbox.Message{m}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	move := MoveInput{Email: work, Folder: "promotions", ID: m.ID, Destination: folder, Kind: "single"}
	if got := s.Move(ctx, move); got.Error == "" {
		t.Fatal("cross-account destination accepted")
	}
	move.Email = personal
	if got := s.Move(ctx, move); got.Error != "" || got.Count != 1 {
		t.Fatalf("single move: %+v", got)
	}
	if got := s.Move(ctx, move); got.Error == "" {
		t.Fatal("stale source accepted")
	}
	if got := s.Folder(ctx, FolderInput{Email: personal, Action: "rename", Folder: folder, Name: "项目"}); got.Error != "" {
		t.Fatal(got.Error)
	}
	s = openDemo(t, s.dir)
	listed(t, s, work, "promotions", m.ID, true)
	listed(t, s, personal, "promotions", m.ID, false)
	row := listed(t, s, personal, folder, m.ID, true)
	if !row.Starred || !row.Unread || row.Folder != folder {
		t.Fatal("moving changed flags or lost the destination")
	}
	accounts := s.State(ctx, struct{}{}).Accounts
	folders := accounts[0].Folders
	if len(accounts[1].Folders) != 0 || len(folders) != 1 || folders[0].ID != folder || folders[0].Name != "项目" || folders[0].Unread != 1 {
		t.Fatal("incorrect folder metadata after reopening")
	}
	read := s.Read(ctx, MailQuery{Email: personal, Folder: folder, ID: m.ID})
	if read.Error != "" || len(read.Messages) != 1 || read.Messages[0].Body != m.Body || !slices.Equal(read.Messages[0].Attachments, m.Attachments) {
		t.Fatal("moved message lost content", read.Error)
	}
	if s.State(ctx, struct{}{}).Accounts[0].Folders[0].Unread != 0 {
		t.Fatal("reading in a custom folder did not clear its unread count")
	}
	if got := s.Folder(ctx, FolderInput{Email: personal, Action: "delete", Folder: folder}); got.Error != "" {
		t.Fatal(got.Error)
	}
	s = openDemo(t, s.dir)
	if listed(t, s, personal, "inbox", m.ID, true).Unread || len(s.State(ctx, struct{}{}).Accounts[0].Folders) != 0 {
		t.Fatal("deleting a folder must return its mail to the ordinary inbox without changing flags")
	}
	if got := s.List(ctx, MailQuery{Email: personal, Folder: folder}); got.Error == "" {
		t.Fatal("deleted folder still accessible")
	}
}

func TestCustomFolderReorder(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	a := createMailFolder(t, s, personal, "A")
	b := createMailFolder(t, s, personal, "B")
	c := createMailFolder(t, s, personal, "C")
	other := createMailFolder(t, s, work, "Other")
	reorder := func(folder, after string) FolderResult {
		return s.Folder(ctx, FolderInput{Email: personal, Action: "reorder", Folder: folder, After: after})
	}
	for _, tc := range []struct{ folder, after string }{
		{a, ""}, {a, a}, {a, "before-inbox"}, {a, "spam"}, {a, other}, {other, a}, {"inbox", b}, {"sent", "trash"},
	} {
		if result := reorder(tc.folder, tc.after); result.Error == "" {
			t.Fatalf("accepted invalid placement %+v", tc)
		}
	}
	check := func(names string, anchors ...string) {
		t.Helper()
		folders := s.State(ctx, struct{}{}).Accounts[0].Folders
		if len(folders) != len(anchors) {
			t.Fatalf("unexpected folders: %+v", folders)
		}
		for i, folder := range folders {
			if folder.Name != names[i:i+1] || folder.After != anchors[i] {
				t.Fatalf("expected %s anchored to %v, got %+v", names, anchors, folders)
			}
		}
	}
	move := func(folder, after string) {
		t.Helper()
		if result := reorder(folder, after); result.Error != "" || result.ID != folder {
			t.Fatalf("moving %q after %q: %+v", folder, after, result)
		}
	}
	check("ABC", "", "", "") // Legacy folders have no stored anchor.
	move(a, c)
	check("BCA", "", "", "trash")
	move(c, "inbox")
	move(a, "inbox")
	check("ACB", "inbox", "inbox", "")
	move(a, c)
	check("CAB", "inbox", "inbox", "")
	move(c, "trash")
	check("ACB", "inbox", "trash", "")
	move(b, "starred")
	for _, anchor := range []string{"drafts", "sent", "subscriptions", "promotions", "junk"} {
		move(a, anchor)
		check("BAC", "starred", anchor, "trash")
	}
	s = openDemo(t, s.dir)
	check("BAC", "starred", "junk", "trash")
}

func TestCustomFolderBatchPreview(t *testing.T) {
	for _, kind := range []string{"sender", "subject", "keyword"} {
		t.Run(kind, func(t *testing.T) {
			ctx, s := t.Context(), openDemo(t, t.TempDir())
			dest := createMailFolder(t, s, personal, "客户")
			anchor := imapFixture(personal, "anchor")
			anchor.Subject = "Re: Delivery ETA"
			related := imapFixture(personal, "related")
			related.From, related.Subject = "contact@demo.invalid", "Other"
			other := imapFixture(personal, "unrelated")
			other.From, other.Subject, other.Preview = "otherwriter@demo.invalid", "Delivery update", "address"
			req := MoveInput{Email: personal, Folder: "inbox", ID: anchor.ID, Kind: kind, Destination: dest, Preview: true}
			switch kind {
			case "sender":
				related.From = "WRITER@demo.invalid"
			case "subject":
				related.Subject = "转发：Fwd: 回复：delivery eta"
			case "keyword":
				related.Preview, req.Value = "What is the eta?", "ETA"
			}
			if err := s.changeMail(personal, []mailbox.Message{anchor, related, other}, nil, nil); err != nil {
				t.Fatal(err)
			}
			preview := s.Move(ctx, req)
			if preview.Error != "" || preview.Count != 2 || len(preview.Examples) != 2 || preview.Token == "" {
				t.Fatalf("preview: %+v", preview)
			}
			listed(t, s, personal, dest, anchor.ID, false)
			req.Preview = false
			if got := s.Move(ctx, req); got.Error == "" {
				t.Fatal("batch moved without confirmation token")
			}
			req.Token = preview.Token
			action(t, s, personal, "inbox", related.ID, "subscriptions")
			if got := s.Move(ctx, req); got.Error == "" {
				t.Fatal("batch moved after the selection changed")
			}
			listed(t, s, personal, "inbox", anchor.ID, true)
			req.Preview, req.Token = true, ""
			req.Token = s.Move(ctx, req).Token
			req.Preview = false
			if got := s.Move(ctx, req); got.Error != "" || got.Count != 1 {
				t.Fatalf("move after preview: %+v", got)
			}
			listed(t, s, personal, dest, anchor.ID, true)
			listed(t, s, personal, "subscriptions", related.ID, true)
			listed(t, s, personal, "inbox", other.ID, true)
		})
	}
}

func TestCustomFolderSaveRule(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	folder := createMailFolder(t, s, personal, "Project")
	save := func(id, kind, value string) {
		t.Helper()
		in := FolderInput{Email: personal, Action: "saveRule", Folder: folder, Rule: id, Kind: kind, Value: value}
		if got := s.Folder(ctx, in); got.Error != "" || got.ID != folder {
			t.Fatalf("save rule: %+v", got)
		}
	}
	deliver := func(id, from, subject, preview string) {
		t.Helper()
		m := imapFixture(personal, id)
		m.From, m.Subject, m.Preview = from, subject, preview
		if err := s.changeMail(personal, []mailbox.Message{m}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	deliver("older", "writer@demo.invalid", "Plan", "Milestone")
	save("", "sender", "  Writer <Writer@demo.invalid>  ")
	save("", "subject", "  回复：Fwd: Re: Plan  ")
	rules := s.State(ctx, struct{}{}).Accounts[0].Folders[0].Rules
	if len(rules) != 2 || rules[0].ID == "" || rules[1].ID == "" || rules[0].ID == rules[1].ID ||
		rules[0].Value != "Writer@demo.invalid" || rules[1].Value != "Plan" {
		t.Fatalf("unexpected saved rules: %+v", rules)
	}
	deliver("sender", "writer@demo.invalid", "Other", "Summary")
	deliver("before-edit", "reader@demo.invalid", "Other", "Milestone")
	listed(t, s, personal, folder, "sender", true)
	save(rules[0].ID, "sender", "writer@demo.invalid") // An edit can still match its own condition.
	save(rules[0].ID, "keyword", "  Milestone  ")
	s = openDemo(t, s.dir)
	want := []MoveRule{{ID: rules[0].ID, Kind: "keyword", Value: "Milestone"}, rules[1]}
	if got := s.State(ctx, struct{}{}).Accounts[0].Folders[0].Rules; !slices.Equal(got, want) {
		t.Fatalf("edit changed rule identity or siblings: %+v", got)
	}
	deliver("previous-sender", "writer@demo.invalid", "Other", "Summary")
	deliver("subject", "reader@demo.invalid", "转发：plan", "Summary")
	deliver("keyword", "reader@demo.invalid", "Other", "Next MILESTONE")
	for _, id := range []string{"older", "before-edit", "previous-sender"} {
		listed(t, s, personal, "inbox", id, true)
	}
	for _, id := range []string{"sender", "subject", "keyword"} {
		listed(t, s, personal, folder, id, true)
	}
}

func TestCustomFolderSaveRuleValidation(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	first := createMailFolder(t, s, personal, "First")
	second := createMailFolder(t, s, personal, "Second")
	other := createMailFolder(t, s, work, "Work")
	save := func(email, folder, id, kind, value string) string {
		return s.Folder(ctx, FolderInput{Email: email, Action: "saveRule", Folder: folder, Rule: id, Kind: kind, Value: value}).Error
	}
	for _, tc := range []struct{ email, folder, kind, value string }{
		{personal, first, "subject", "Report"},
		{personal, first, "sender", "writer@demo.invalid"},
		{personal, second, "keyword", "Note"},
		{work, other, "subject", "Report"},
	} {
		if problem := save(tc.email, tc.folder, "", tc.kind, tc.value); problem != "" {
			t.Fatal(problem)
		}
	}
	before := s.State(ctx, struct{}{}).Accounts[0].Folders
	id := before[0].Rules[0].ID
	for _, tc := range []struct{ folder, id, kind, value string }{
		{first, "", "single", "message-id"},
		{first, "", "sender", "not an address"},
		{first, "", "sender", "one@demo.invalid, two@demo.invalid"},
		{first, "", "sender", strings.Repeat("a", 321) + "@demo.invalid"},
		{first, "", "subject", "回复：Fwd: "},
		{first, "", "subject", strings.Repeat("题", 421)},
		{first, "", "keyword", "  "},
		{first, "", "keyword", "first\nsecond"},
		{first, "", "keyword", strings.Repeat("词", 121)},
		{first, "", "subject", "Re: REPORT"},
		{first, id, "sender", "Author <WRITER@demo.invalid>"},
		{first, id, "keyword", " note "},
		{second, "", "subject", "转发：report"},
		{second, id, "subject", "Other"},
		{first, "missing", "keyword", "Other"},
		{other, "", "keyword", "Other"},
		{"inbox", "", "keyword", "Other"},
	} {
		if problem := save(personal, tc.folder, tc.id, tc.kind, tc.value); problem == "" {
			t.Errorf("accepted invalid rule: %+v", tc)
		}
	}
	after := s.State(ctx, struct{}{}).Accounts[0].Folders
	for i, f := range before {
		if !slices.Equal(f.Rules, after[i].Rules) {
			t.Fatalf("rejected changes modified folder rules: %+v", after[i])
		}
	}
}

func TestCustomFolderIncomingRules(t *testing.T) {
	ctx, s := t.Context(), popService(t)
	folder := createMailFolder(t, s, popAddress, "Orders")
	fetch := func(messages ...mailbox.Message) MailResult {
		t.Helper()
		result := s.list(ctx, MailQuery{Email: popAddress, Folder: "inbox"}, func(context.Context, mailbox.Account, map[string]bool) ([]mailbox.Message, error) {
			return messages, nil
		})
		if result.Error != "" {
			t.Fatal(result.Error)
		}
		return result
	}
	var batch []mailbox.Message
	for i := 1; i <= 52; i++ {
		batch = append(batch, popLetter(i))
	}
	batch[51].Subject = "Flash sale"
	if !fetch(batch...).More {
		t.Fatal("expected more than one page of mail")
	}
	req := MoveInput{Email: popAddress, Folder: "inbox", ID: "pop-1", Destination: folder, Kind: "sender", Automatic: true, Preview: true}
	preview := s.Move(ctx, req)
	if preview.Count != 51 || len(preview.Examples) > 3 || preview.Error != "" {
		t.Fatalf("preview did not cover all pages of the source folder: %+v", preview)
	}
	req.Preview, req.Token = false, preview.Token
	if got := s.Move(ctx, req); got.Count != 51 || got.Error != "" {
		t.Fatalf("batch move: %+v", got)
	}
	s = openDemo(t, s.dir)
	account := s.State(ctx, struct{}{}).Accounts[0]
	if account.Unread != 0 || len(account.Folders) != 1 || account.Folders[0].Unread != 51 || len(account.Folders[0].Rules) != 1 {
		t.Fatal("batch or rule did not persist")
	}
	listed(t, s, popAddress, "promotions", "pop-52", true)
	action(t, s, popAddress, folder, "pop-51", "inbox")
	if rows := fetch(popLetter(53)).Messages; len(rows) != 1 || rows[0].ID != "pop-51" {
		t.Fatal("new match was not moved or a manual override was lost")
	}
	listed(t, s, popAddress, folder, "pop-53", true)
	rule := account.Folders[0].Rules[0]
	if got := s.Folder(ctx, FolderInput{Email: popAddress, Action: "removeRule", Folder: folder, Rule: rule.ID}); got.Error != "" {
		t.Fatal(got.Error)
	}
	s = openDemo(t, s.dir)
	if rows := fetch(popLetter(54)).Messages; len(rows) != 2 || rows[0].ID != "pop-54" {
		t.Fatal("removed rule still moved new mail")
	}
	listed(t, s, popAddress, folder, "pop-53", true)
}

func TestCustomFolderIMAPViewAndFlags(t *testing.T) {
	const email = "reader@demo.invalid"
	ctx, s := t.Context(), letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	folder := createMailFolder(t, s, email, "客户")
	one := imapFixture(email, "imap-1-00000000000000000000000000000001")
	two := imapFixture(email, "imap-2-00000000000000000000000000000001")
	refresh := func(rows ...mailbox.Message) {
		t.Helper()
		d := s.read()
		sync := newSync(d, email)
		sync.cursor = mailbox.InboxCursor{Validity: 1, UID: uint32(len(rows))}
		list := func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error) {
			return rows, nil
		}
		if err := s.refreshIMAP(ctx, d, email, "inbox", list, sync); err != nil || sync.update.NewCount != 0 {
			t.Fatalf("unexpected primary inbox notification: %+v, %v", sync.update, err)
		}
	}
	refresh(one)
	move := MoveInput{Email: email, Folder: "inbox", ID: one.ID, Destination: folder, Kind: "subject", Automatic: true, Preview: true}
	move.Token = s.Move(ctx, move).Token
	move.Preview = false
	if got := s.Move(ctx, move); got.Error != "" || got.Count != 1 {
		t.Fatalf("move cached IMAP mail: %+v", got)
	}
	refresh(two, one)
	s = openDemo(t, s.dir)
	rows := s.List(ctx, MailQuery{Email: email, Folder: folder, Cached: true})
	if rows.Error != "" || len(rows.Messages) != 2 {
		t.Fatal("IMAP folder lost moved messages after resync", rows.Error)
	}
	calls := 0
	apply := func(_ context.Context, _ mailbox.Account, source, id, flag string) error {
		calls++
		if source != "inbox" || id != two.ID || flag != "read" {
			t.Fatal("flag sent to wrong physical mailbox")
		}
		return nil
	}
	if got := s.actionWith(ctx, ActionInput{email, "inbox", two.ID, "read"}, apply); got.Error == "" || calls != 0 {
		t.Fatal("stale view allowed to modify server flags")
	}
	if got := s.actionWith(ctx, ActionInput{email, folder, two.ID, "read"}, apply); got.Error != "" || calls != 1 {
		t.Fatal("IMAP flag update failed", got.Error)
	}
	if account := s.State(ctx, struct{}{}).Accounts[0]; account.Unread != 0 || account.Folders[0].Unread != 1 {
		t.Fatal("unread counts diverged after IMAP flag update")
	}
}

func TestCustomFolderFutureKeywords(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	first := createMailFolder(t, s, personal, "Invoices")
	second := createMailFolder(t, s, personal, "Delivery")
	save := func(destination, value string) MoveResult {
		t.Helper()
		req := MoveInput{Email: personal, Folder: "inbox", ID: "in-1", Destination: destination, Kind: "keyword", Value: value, Preview: true}
		preview := s.Move(ctx, req)
		if preview.Error != "" || preview.Count != 0 || preview.Token == "" {
			t.Fatalf("expected an empty preview for a future keyword: %+v", preview)
		}
		req.Preview, req.Automatic, req.Token = false, true, preview.Token
		return s.Move(ctx, req)
	}
	for _, tc := range []struct{ destination, value string }{
		{second, "Courier"}, {first, "Invoice"}, {first, "INVOICE"},
	} {
		if r := save(tc.destination, tc.value); r.Error != "" || r.Count != 0 {
			t.Fatalf("failed to save a future-only rule: %+v", r)
		}
	}
	if r := save(second, "invoice"); r.Error == "" {
		t.Fatal("identical rule routed to two different folders")
	}
	if folders := s.State(ctx, struct{}{}).Accounts[0].Folders; len(folders[0].Rules) != 1 || len(folders[1].Rules) != 1 {
		t.Fatal("duplicate rule saved")
	}
	both := imapFixture(personal, "both")
	both.Subject, both.Preview = "COURIER status", "invoice enclosed"
	one := imapFixture(personal, "one")
	one.Subject = "Courier status"
	if err := s.changeMail(personal, []mailbox.Message{both, one}, nil, nil); err != nil {
		t.Fatal(err)
	}
	listed(t, s, personal, first, both.ID, true)
	listed(t, s, personal, second, one.ID, true)
	listed(t, s, personal, "inbox", "in-1", true)

	if result := s.Folder(ctx, FolderInput{Email: personal, Action: "reorder", Folder: second, After: "inbox"}); result.Error != "" {
		t.Fatal(result.Error)
	}
	s = openDemo(t, s.dir)
	folders := s.State(ctx, struct{}{}).Accounts[0].Folders
	if len(folders) != 2 || folders[0].ID != second || folders[0].Unread != 1 || len(folders[0].Rules) != 1 || folders[0].Rules[0].Value != "Courier" {
		t.Fatalf("reordering lost folder metadata: %+v", folders)
	}
	// Priority follows the new sidebar order for future deliveries only.
	later := both
	later.ID = "after-reorder"
	if err := s.changeMail(personal, []mailbox.Message{later}, nil, nil); err != nil {
		t.Fatal(err)
	}
	listed(t, s, personal, second, later.ID, true)
	listed(t, s, personal, first, both.ID, true)
}

func TestCustomFolderMoveDuringIMAPSync(t *testing.T) {
	const email = "reader@demo.invalid"
	ctx, s := t.Context(), letterDemo(t)
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	folder := createMailFolder(t, s, email, "Important")
	older := imapFixture(email, "imap-5-00000000000000000000000000000005")
	if err := s.changeMail(email, []mailbox.Message{older}, nil, nil); err != nil {
		t.Fatal(err)
	}
	d := s.read()
	sync := newSync(d, email)
	list := func(context.Context, mailbox.Account, string, int, map[string]mailbox.Message) ([]mailbox.Message, error) {
		// This refresh began before the user filed the message. It requested
		// only the latest window, which no longer contains the older UID.
		move := MoveInput{Email: email, Folder: "inbox", ID: older.ID, Destination: folder, Kind: "single"}
		if result := s.Move(ctx, move); result.Error != "" {
			t.Fatal(result.Error)
		}
		return nil, nil
	}
	if err := s.refreshIMAP(ctx, d, email, "inbox", list, sync); err != nil || !sync.stale {
		t.Fatalf("expected a stale snapshot after a concurrent move, got %v, %v", sync.stale, err)
	}
	rows := s.List(ctx, MailQuery{Email: email, Folder: folder, Cached: true})
	if len(rows.Messages) != 1 || rows.Messages[0].ID != older.ID {
		t.Fatal("a stale IMAP window evicted a newly filed message")
	}
}

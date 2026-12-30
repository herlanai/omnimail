package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/compose"
)

func savedContacts(t *testing.T, s *Service, owner string) []Contact {
	t.Helper()
	result := s.ListContacts(t.Context(), ContactListInput{Owner: owner})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	return slices.DeleteFunc(result.Contacts, func(c Contact) bool { return c.Example })
}

func TestContactLifecycleAndStaleUpdates(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	add := ContactInput{Name: " 李明 ", Email: " ming@example.org ", Group: " 朋友 ", Company: " 工作室 ", Phone: " +1 (555) 555-1234 ", Favorite: true}
	original := Contact{Name: "李明", Email: "ming@example.org", Group: "朋友", Company: "工作室", Phone: "+1 (555) 555-1234", Favorite: true}
	if got := s.Contact(ctx, add); got.Error != "" {
		t.Fatal(got.Error)
	}
	s = openDemo(t, s.dir)
	if book := s.State(ctx, struct{}{}).Contacts; len(book) != len(demoContacts)+1 || book[0] != original || !book[1].Example {
		t.Fatalf("lost contact fields or demo flags: %+v", book)
	}
	if book := savedContacts(t, s, personal); !slices.Equal(book, []Contact{original}) {
		t.Fatalf("wrong contacts after reopening: %+v", book)
	}
	if book := savedContacts(t, s, work); !slices.Equal(book, []Contact{original}) {
		t.Fatalf("other sender cannot see shared contacts: %+v", book)
	}
	// A stale edit must not overwrite even a favorite-only change.
	edit := add
	edit.Owner = work
	edit.Original, edit.Favorite = &original, false
	if got := s.Contact(ctx, edit); got.Error != "" {
		t.Fatal(got.Error)
	}
	for _, remove := range []bool{true, false} {
		edit.Remove = remove
		if got := s.Contact(ctx, edit); got.Error != staleContact {
			t.Fatalf("stale mutation (remove=%t) accepted: %s", remove, got.Error)
		}
	}
	updated := original
	updated.Favorite = false
	if got := savedContacts(t, s, personal); !slices.Equal(got, []Contact{updated}) {
		t.Fatalf("unexpected favorite update: %+v", got)
	}
	rename := ContactInput{Owner: personal, Original: &updated, Name: "周明", Email: "zhouming@example.org"}
	if got := s.Contact(ctx, rename); got.Error != "" {
		t.Fatal(got.Error)
	}
	s = openDemo(t, s.dir)
	renamed := Contact{Name: rename.Name, Email: rename.Email}
	if got := savedContacts(t, s, personal); !slices.Equal(got, []Contact{renamed}) {
		t.Fatalf("rename did not clear optional fields: %+v", got)
	}
	rename.Original, rename.Remove = &renamed, true
	if got := s.Contact(ctx, rename); got.Error != "" {
		t.Fatal(got.Error)
	}
	if got := savedContacts(t, openDemo(t, s.dir), personal); len(got) != 0 {
		t.Fatal("removed contact reappeared")
	}
}

func TestContactCompatibilityAndAddressResolution(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	path := filepath.Join(s.dir, "workspace.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]json.RawMessage
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	// Original workspaces stored only the name and email from compose.Address.
	old["Contacts"] = json.RawMessage(`{"studio@example.com":[{"Name":"李明","Email":"old@example.org"}]}`)
	raw, err = json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s = openDemo(t, s.dir)
	original := Contact{Name: "李明", Email: "old@example.org"}
	if got := savedContacts(t, s, work); !slices.Equal(got, []Contact{original}) {
		t.Fatalf("old workspace contacts: %+v", got)
	}
	edit := ContactInput{Owner: work, Name: original.Name, Email: "updated@example.org", Original: &original,
		Group: "People", Phone: "Private phone", Company: "Company details", Favorite: true}
	if got := s.Contact(ctx, edit); got.Error != "" {
		t.Fatal(got.Error)
	}
	d := s.read()
	want := compose.Address{Name: edit.Name, Email: edit.Email}
	if addresses := d.contacts(); !slices.Equal(addresses, append([]compose.Address{want}, demoContacts...)) {
		t.Fatalf("wrong compose projection: %+v", addresses)
	}
	chat := checkSaved(t, s, s.Chat(ctx, ChatInput{Email: personal, Text: "用工作邮箱给李明写封邮件，主题是设计反馈"}), work)
	if chat.Draft.To != edit.Email {
		t.Fatalf("wrong address after editing: %q", chat.Draft.To)
	}
	// Quick picker removals still send only the saved name and email.
	if got := s.Contact(ctx, ContactInput{Owner: work, Name: edit.Name, Email: edit.Email, Remove: true}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if got := savedContacts(t, s, work); len(got) != 0 {
		t.Fatal("quick picker removal failed")
	}
}

func TestContactValidationAndExamples(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	add := ContactInput{Owner: personal, Name: "Alex", Email: "alex@example.org", Group: strings.Repeat("组", 32),
		Company: strings.Repeat("名", 80), Phone: strings.Repeat("1", 32)}
	if got := s.Contact(ctx, add); got.Error != "" {
		t.Fatal(got.Error)
	}
	original := savedContacts(t, s, personal)[0]
	example := s.State(ctx, struct{}{}).Contacts[1]
	if !example.Example {
		t.Fatal("expected a bundled example")
	}
	for name, mutate := range map[string]func(*ContactInput){
		"email":                   func(p *ContactInput) { p.Email = "ALEX@example.org" },
		"invalid address":         func(p *ContactInput) { p.Email = "no-address" },
		"invalid name":            func(p *ContactInput) { p.Name = "Name, Name" },
		"group length":            func(p *ContactInput) { p.Group = add.Group + "!" },
		"company length":          func(p *ContactInput) { p.Company = add.Company + "!" },
		"phone length":            func(p *ContactInput) { p.Phone = add.Phone + "!" },
		"group newline":           func(p *ContactInput) { p.Group = "one\ntwo" },
		"company tab":             func(p *ContactInput) { p.Company = "one\ttwo" },
		"phone control":           func(p *ContactInput) { p.Phone = "555\x00-222" },
		"example address on edit": func(p *ContactInput) { p.Original, p.Email = &original, example.Email },
		"example edit":            func(p *ContactInput) { p.Original = &example },
		"example removal":         func(p *ContactInput) { p.Name, p.Email, p.Remove = example.Name, example.Email, true },
		"mismatched delete":       func(p *ContactInput) { p.Original, p.Remove = &original, true },
	} {
		t.Run(name, func(t *testing.T) {
			r := ContactInput{Owner: personal, Name: "Casey", Email: "casey@example.org"}
			mutate(&r)
			if got := s.Contact(t.Context(), r); got.Error == "" {
				t.Fatal("bad update accepted")
			}
		})
	}
	if got := savedContacts(t, s, personal); !slices.Equal(got, []Contact{original}) {
		t.Fatal("invalid updates changed the saved contacts")
	}
}

func TestContactRecipientSeparators(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	original := Contact{Name: "Alex", Email: "alex@example.org"}
	if got := s.Contact(ctx, ContactInput{Owner: personal, Name: original.Name, Email: original.Email}); got.Error != "" {
		t.Fatal(got.Error)
	}
	for _, separator := range ",;，；" {
		legacy := Contact{Name: "Casey", Email: "first" + string(separator) + "last@example.org"}
		r := ContactInput{Owner: personal, Name: legacy.Name, Email: legacy.Email}
		if got := s.Contact(ctx, r); got.Error == "" {
			t.Fatalf("added address with %q", separator)
		}
		r.Original = &original
		if got := s.Contact(ctx, r); got.Error == "" {
			t.Fatalf("edited address to include %q", separator)
		}
		if err := s.update(func(d *store) {
			d.AddressBook = append(d.AddressBook, legacy)
		}); err != nil {
			t.Fatal(err)
		}
		r.Remove, r.Original = true, nil
		if separator == '，' || separator == '；' {
			r.Original = &legacy
		}
		if got := s.Contact(ctx, r); got.Error != "" {
			t.Fatalf("could not remove old address with %q: %s", separator, got.Error)
		}
	}
	if got := savedContacts(t, s, personal); !slices.Equal(got, []Contact{original}) {
		t.Fatalf("unexpected contacts: %+v", got)
	}
}

func TestSharedContactsSurviveAccountChanges(t *testing.T) {
	s, ctx := popService(t), t.Context()
	const second = "other@demo.invalid"
	addIMAPFixture(t, s, second, "imap.demo.invalid")
	p := Contact{Name: "Alex", Email: "alex@example.org", Group: "Team", Favorite: true}
	add := ContactInput{Owner: popAddress, Name: p.Name, Email: p.Email, Group: p.Group, Favorite: true}
	if got := s.Contact(ctx, add); got.Error != "" {
		t.Fatal(got.Error)
	}
	add.Owner, add.Email = second, "ALEX@example.org"
	if got := s.Contact(ctx, add); got.Error == "" {
		t.Fatal("accepted duplicate address from another mailbox")
	}
	for _, email := range []string{second, popAddress} {
		prefs := s.State(ctx, struct{}{}).Prefs
		prefs.Email = email
		if got := s.Preferences(ctx, prefs); got.Error != "" {
			t.Fatal(got.Error)
		}
		s = openDemo(t, s.dir)
		if got := s.State(ctx, struct{}{}).Contacts; !slices.Equal(got, []Contact{p}) {
			t.Fatalf("missing shared contact or exposed example in %s: %+v", email, got)
		}
	}
	for _, email := range []string{popAddress, second} {
		if got := s.Disconnect(ctx, RemoveInput{Email: email}); got.Error != "" {
			t.Fatal(got.Error)
		}
		s = openDemo(t, s.dir)
		if got := savedContacts(t, s, ""); !slices.Equal(got, []Contact{p}) {
			t.Fatalf("lost shared contact on disconnect of %s: %+v", email, got)
		}
	}
	if got := s.Contact(ctx, ContactInput{Name: p.Name, Email: p.Email, Original: &p, Remove: true}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if got := savedContacts(t, openDemo(t, s.dir), ""); len(got) != 0 {
		t.Fatal("deleted contact reappeared after restarting")
	}
}

func TestMergeLegacyAddressBooks(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	// Work is second alphabetically, but preferred for conflicting metadata.
	prefs := s.State(ctx, struct{}{}).Prefs
	prefs.Email = work
	if got := s.Preferences(ctx, prefs); got.Error != "" {
		t.Fatal(got.Error)
	}
	path := filepath.Join(s.dir, "workspace.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	delete(data, "AddressBook")
	data["Contacts"] = json.RawMessage(`{
		"lin@example.com":[
			{"name":"旧名","email":"MING@example.org","phone":"010-1","group":"Home","favorite":true},
			{"name":"李明","email":"other@example.org"}
		],
		"studio@example.com":[{"name":"李明","email":"ming@example.org","company":"Studio","group":"Work"}]
	}`)
	raw, err = json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	want := []Contact{
		{Name: "李明", Email: "ming@example.org", Group: "Work", Company: "Studio", Phone: "010-1", Favorite: true},
		{Name: "李明", Email: "other@example.org"},
	}
	for range 2 {
		s = openDemo(t, s.dir)
		if got := savedContacts(t, s, ""); !slices.Equal(got, want) {
			t.Fatalf("migration lost or duplicated contacts: %+v", got)
		}
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"Contacts":`) || !strings.Contains(string(raw), `"AddressBook":[`) {
		t.Fatal("workspace did not switch to a single address book")
	}
	if res := s.Chat(ctx, ChatInput{Email: personal, Text: "给李明写封邮件，主题是明天的会议"}); res.Chat == nil || res.Chat.Saved || res.Chat.Draft == nil || res.Chat.Draft.To != "" {
		t.Fatalf("ambiguous name should require an address: %+v", res)
	}
	if got := s.Contact(ctx, ContactInput{Name: want[0].Name, Email: want[0].Email, Original: &want[0], Remove: true}); got.Error != "" {
		t.Fatal(got.Error)
	}
	s = openDemo(t, s.dir)
	if got := savedContacts(t, s, personal); !slices.Equal(got, want[1:]) {
		t.Fatalf("migrated records came back after delete: %+v", got)
	}
}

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
	add := ContactInput{Owner: personal, Name: " 李明 ", Email: " ming@example.org ", Group: " 朋友 ", Company: " 工作室 ", Phone: " +1 (555) 555-1234 ", Favorite: true}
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
	if book := savedContacts(t, s, work); len(book) != 0 {
		t.Fatalf("contact escaped sender's address book: %+v", book)
	}
	// A stale edit must not overwrite even a favorite-only change.
	edit := add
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
	owner, _ := d.account(work)
	want := compose.Address{Name: edit.Name, Email: edit.Email}
	if addresses := d.contacts(owner); !slices.Equal(addresses, append([]compose.Address{want}, demoContacts...)) {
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
		"name":                    func(p *ContactInput) { p.Name = "alex" },
		"email":                   func(p *ContactInput) { p.Email = "ALEX@example.org" },
		"invalid address":         func(p *ContactInput) { p.Email = "no-address" },
		"invalid name":            func(p *ContactInput) { p.Name = "Name, Name" },
		"group length":            func(p *ContactInput) { p.Group = add.Group + "!" },
		"company length":          func(p *ContactInput) { p.Company = add.Company + "!" },
		"phone length":            func(p *ContactInput) { p.Phone = add.Phone + "!" },
		"group newline":           func(p *ContactInput) { p.Group = "one\ntwo" },
		"company tab":             func(p *ContactInput) { p.Company = "one\ttwo" },
		"phone control":           func(p *ContactInput) { p.Phone = "555\x00-222" },
		"example name":            func(p *ContactInput) { p.Name = example.Name },
		"example address on edit": func(p *ContactInput) { p.Original, p.Email = &original, example.Email },
		"example edit":            func(p *ContactInput) { p.Original = &example },
		"example removal":         func(p *ContactInput) { p.Name, p.Email, p.Remove = example.Name, example.Email, true },
		"wrong owner":             func(p *ContactInput) { p.Owner, p.Original = work, &original },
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
			d.Contacts[personal] = append(d.Contacts[personal], legacy)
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

func TestContactVisibleAccountsOnly(t *testing.T) {
	s, ctx := popService(t), t.Context()
	const second = "other@demo.invalid"
	addIMAPFixture(t, s, second, "imap.demo.invalid")
	for _, owner := range []string{personal, work, "unknown@example.org", ""} {
		if got := s.ListContacts(ctx, ContactListInput{Owner: owner}); got.Error != missingAccount || got.Contacts != nil {
			t.Fatalf("hidden address book %s was accessible", owner)
		}
		if got := s.Contact(ctx, ContactInput{Owner: owner, Name: "Alex", Email: "alex@example.org"}); got.Error != missingAccount {
			t.Fatalf("hidden address book %s was writable", owner)
		}
	}
	for _, owner := range []string{popAddress, second} {
		if got := savedContacts(t, s, owner); len(got) > 0 {
			t.Fatal("demo or another account's contacts in a connected mailbox")
		}
		if got := s.Contact(ctx, ContactInput{Owner: owner, Name: "Alex", Email: "alex@example.org", Group: owner}); got.Error != "" {
			t.Fatal(got.Error)
		}
	}
	s = openDemo(t, s.dir)
	for _, owner := range []string{popAddress, second} {
		got := s.ListContacts(ctx, ContactListInput{Owner: strings.ToUpper(owner)})
		if got.Error != "" || len(got.Contacts) != 1 || got.Contacts[0].Example || got.Contacts[0].Group != owner {
			t.Fatalf("contacts mixed between accounts: %+v", got)
		}
	}
}

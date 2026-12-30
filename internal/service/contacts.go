package service

import (
	"cmp"
	"context"
	"maps"
	"net/mail"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/compose"
)

// Older clients may still send an owner. It no longer scopes any action.
type ContactListInput struct {
	Owner string `json:"owner,omitempty"`
}

type ContactListResult struct {
	Contacts []Contact `json:"contacts"`
	Error    string    `json:"error"`
}

type ContactInput struct {
	Owner    string   `json:"owner,omitempty"`
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Remove   bool     `json:"remove"`
	Group    string   `json:"group,omitempty"`
	Company  string   `json:"company,omitempty"`
	Phone    string   `json:"phone,omitempty"`
	Favorite bool     `json:"favorite,omitempty"`
	Original *Contact `json:"original,omitempty"`
}

// Migrate by address, never by name. Prefer the selected mailbox's values
// on conflicts, fill blank fields from the others and keep every favorite.
func (d *store) mergeContacts(legacy map[string][]Contact) {
	byEmail := make(map[string]int)
	add := func(people []Contact) {
		for _, p := range people {
			if p.Example {
				continue
			}
			p.Email = strings.TrimSpace(p.Email)
			key := strings.ToLower(p.Email)
			if i, ok := byEmail[key]; ok && key != "" {
				c := &d.AddressBook[i]
				c.Name = cmp.Or(c.Name, p.Name)
				c.Group = cmp.Or(c.Group, p.Group)
				c.Company = cmp.Or(c.Company, p.Company)
				c.Phone = cmp.Or(c.Phone, p.Phone)
				c.Favorite = c.Favorite || p.Favorite
				continue
			}
			byEmail[key] = len(d.AddressBook)
			d.AddressBook = append(d.AddressBook, p)
		}
	}
	shared := d.AddressBook
	d.AddressBook = nil
	add(shared)
	add(legacy[d.Prefs.Email])
	for _, email := range slices.Sorted(maps.Keys(legacy)) {
		if email != d.Prefs.Email {
			add(legacy[email])
		}
	}
}

func (d store) contactBook() []Contact {
	book := slices.Clone(d.AddressBook)
	if !slices.ContainsFunc(d.Accounts, func(a Account) bool { return !a.Local }) {
		for _, p := range demoContacts {
			if slices.ContainsFunc(book, func(c Contact) bool { return strings.EqualFold(c.Email, p.Email) }) {
				continue
			}
			book = append(book, Contact{Name: p.Name, Email: p.Email, Example: true})
		}
	}
	return book
}

// Name resolution only needs addresses. Keep private contact details out of
// compose requests, even when the user switches the sender in a chat.
func (d store) contacts() []compose.Address {
	var addresses []compose.Address
	for _, p := range d.contactBook() {
		addresses = append(addresses, compose.Address{Name: p.Name, Email: p.Email})
	}
	return addresses
}

func (s *Service) ListContacts(_ context.Context, _ ContactListInput) ContactListResult {
	return ContactListResult{Contacts: s.read().contactBook()}
}

const staleContact = "联系人已变更或已移除，请刷新后重试"

// Only explicit address-book actions can add or update contacts. Inbound mail
// is never allowed to change the address book.
func (s *Service) Contact(ctx context.Context, r ContactInput) Status {
	s.write.Lock()
	defer s.write.Unlock()
	if ctx.Err() != nil {
		return Status{actionCanceled}
	}
	d := s.read()
	next := Contact{
		Name: strings.TrimSpace(r.Name), Email: strings.TrimSpace(r.Email),
		Group: strings.TrimSpace(r.Group), Company: strings.TrimSpace(r.Company),
		Phone: strings.TrimSpace(r.Phone), Favorite: r.Favorite,
	}
	if !r.Remove {
		// The editor splits recipients on these delimiters. Older entries
		// containing them must still be removable by their exact identity.
		addr, err := mail.ParseAddress(next.Email)
		if err != nil || addr.Address != next.Email || len(next.Email) > 254 || strings.ContainsAny(next.Email, ",;，；") ||
			!validLabel(next.Name, 32) || strings.ContainsAny(next.Name, "@，,。") {
			return Status{"请填写正确的姓名和邮箱地址"}
		}
		if next.Group != "" && !validLabel(next.Group, 32) || next.Phone != "" && !validLabel(next.Phone, 32) ||
			next.Company != "" && !validLabel(next.Company, 80) {
			return Status{"分组和电话最多 32 个字符，公司最多 80 个字符，均需填写为单行"}
		}
	}

	book := d.contactBook()
	index := -1
	if r.Original != nil {
		if r.Original.Example {
			return Status{"示例联系人只能查看"}
		}
		// Compare the complete prior record, including metadata-only changes.
		index = slices.Index(book, *r.Original)
		if index < 0 || r.Remove && (next.Name != r.Original.Name || next.Email != r.Original.Email) {
			return Status{staleContact}
		}
	} else if r.Remove {
		// The original quick picker sends just the exact name and email.
		index = slices.IndexFunc(book, func(c Contact) bool { return c.Name == next.Name && c.Email == next.Email })
		if index < 0 {
			return Status{staleContact}
		}
		if book[index].Example {
			return Status{"示例联系人只能查看"}
		}
	}
	if !r.Remove {
		for i, p := range book {
			if i != index && strings.EqualFold(p.Email, next.Email) {
				return Status{"此邮箱已在通讯录中"}
			}
		}
	}
	err := s.update(func(d *store) {
		switch {
		case r.Remove:
			d.AddressBook = slices.Delete(d.AddressBook, index, index+1)
		case index >= 0:
			d.AddressBook[index] = next
		default:
			d.AddressBook = slices.Insert(d.AddressBook, 0, next)
		}
	})
	if err != nil {
		return Status{diskError}
	}
	return Status{}
}

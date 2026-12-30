package service

import (
	"context"
	"net/mail"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/compose"
)

type ContactListInput struct {
	Owner string `json:"owner"`
}

type ContactListResult struct {
	Contacts []Contact `json:"contacts"`
	Error    string    `json:"error"`
}

type ContactInput struct {
	Owner    string   `json:"owner"`
	Name     string   `json:"name"`
	Email    string   `json:"email"`
	Remove   bool     `json:"remove"`
	Group    string   `json:"group,omitempty"`
	Company  string   `json:"company,omitempty"`
	Phone    string   `json:"phone,omitempty"`
	Favorite bool     `json:"favorite,omitempty"`
	Original *Contact `json:"original,omitempty"`
}

func (d store) contactOwner(email string) (Account, bool) {
	for _, a := range d.visibleAccounts() {
		if strings.EqualFold(a.Email, email) {
			return a, true
		}
	}
	return Account{}, false
}

func (d store) contactBook(a Account) []Contact {
	book := slices.Clone(d.Contacts[a.Email])
	if a.Local {
		for _, p := range demoContacts {
			book = append(book, Contact{Name: p.Name, Email: p.Email, Example: true})
		}
	}
	return book
}

// Name resolution only needs addresses. Keep private contact details out of
// compose requests, even when the user switches the sender in a chat.
func (d store) contacts(a Account) []compose.Address {
	var addresses []compose.Address
	for _, p := range d.Contacts[a.Email] {
		addresses = append(addresses, compose.Address{Name: p.Name, Email: p.Email})
	}
	if a.Local {
		addresses = append(addresses, demoContacts...)
	}
	return addresses
}

func (s *Service) ListContacts(_ context.Context, r ContactListInput) ContactListResult {
	d := s.read()
	a, ok := d.contactOwner(r.Owner)
	if !ok {
		return ContactListResult{Error: missingAccount}
	}
	return ContactListResult{Contacts: d.contactBook(a)}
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
	a, ok := d.contactOwner(r.Owner)
	if !ok {
		return Status{missingAccount}
	}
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

	book := d.contactBook(a)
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
			if i != index && (strings.EqualFold(p.Name, next.Name) || strings.EqualFold(p.Email, next.Email)) {
				return Status{"此姓名或邮箱已在当前通讯录中"}
			}
		}
	}
	err := s.update(func(d *store) {
		if d.Contacts == nil {
			d.Contacts = make(map[string][]Contact)
		}
		saved := d.Contacts[a.Email]
		switch {
		case r.Remove:
			d.Contacts[a.Email] = slices.Delete(saved, index, index+1)
		case index >= 0:
			saved[index] = next
		default:
			d.Contacts[a.Email] = slices.Insert(saved, 0, next)
		}
	})
	if err != nil {
		return Status{diskError}
	}
	return Status{}
}

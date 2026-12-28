package service

import (
	"context"
	"net/mail"
	"slices"
	"strings"
	"unicode"

	"github.com/herlanai/omnimail/internal/compose"
)

// Only contacts explicitly saved in OmniMail participate in name resolution.
// Inbound mail is never allowed to change the address book.
type ContactInput struct {
	Owner  string `json:"owner"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Remove bool   `json:"remove"`
}

func (d store) contacts(a Account) []compose.Address {
	contacts := d.Contacts[a.Email]
	if a.Local {
		return slices.Concat(contacts, demoContacts)
	}
	return contacts
}

func (s *Service) Contact(_ context.Context, r ContactInput) Status {
	s.write.Lock()
	defer s.write.Unlock()
	d := s.read()
	a, ok := d.account(r.Owner)
	if !ok {
		return Status{missingAccount}
	}
	name, email := strings.TrimSpace(r.Name), strings.TrimSpace(r.Email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 || name == "" || len([]rune(name)) > 32 || strings.ContainsAny(name, "@，,。") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return Status{"请填写正确的姓名和邮箱地址"}
	}
	if !r.Remove {
		for _, p := range d.contacts(a) {
			if strings.EqualFold(p.Name, name) || strings.EqualFold(p.Email, email) {
				return Status{"此姓名或邮箱已在当前通讯录中"}
			}
		}
	}
	err = s.update(func(d *store) {
		if d.Contacts == nil {
			d.Contacts = make(map[string][]compose.Address)
		}
		if r.Remove {
			d.Contacts[a.Email] = slices.DeleteFunc(d.Contacts[a.Email], func(c compose.Address) bool { return c.Email == email && c.Name == name })
		} else {
			d.Contacts[a.Email] = append([]compose.Address{{Name: name, Email: email}}, d.Contacts[a.Email]...)
		}
	})
	if err != nil {
		return Status{diskError}
	}
	return Status{}
}

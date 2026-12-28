// Package service coordinates the assistant, mailbox adapters and local history.
// All snapshots handed to OmniWeb are immutable. Changes are written atomically.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
)

type Account struct {
	Name   string           `json:"name"`
	Email  string           `json:"email"`
	Local  bool             `json:"local"`
	Google bool             `json:"google"`
	Server *mailbox.Account `json:"server,omitempty"`
	Unread int              `json:"unread"`
	Drafts int              `json:"drafts"`
}

type Prefs struct {
	Language string `json:"language,omitempty"`
	Email    string `json:"email"`
	Glaze    string `json:"glaze"`
	Dark     bool   `json:"dark"`
}

type Model struct {
	URL  string `json:"url"`
	Name string `json:"name"`
	Key  bool   `json:"key"`
}

type Turn struct {
	User  string `json:"user"`
	Reply string `json:"reply"`
}

type Chat struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Email     string         `json:"email"`
	Turns     []Turn         `json:"turns"`
	Draft     *compose.Draft `json:"draft"`
	MessageID string         `json:"messageId"`
	Saved     bool           `json:"saved"`
	Warning   string         `json:"warning"`
}

type Contact struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Example bool   `json:"example"`
}

type Snapshot struct {
	GoogleClientID string    `json:"googleClientId"`
	Accounts       []Account `json:"accounts"`
	Contacts       []Contact `json:"contacts"`
	Chats          []Chat    `json:"chats"`
	Prefs          Prefs     `json:"prefs"`
	Model          Model     `json:"model"`
	Desktop        bool      `json:"desktop"`
}

type store struct {
	GoogleClientID string
	Secrets        map[string]string
	Contacts       map[string][]compose.Address
	Accounts       []Account
	Servers        map[string]mailbox.Account
	Messages       map[string][]mailbox.Message
	// Local Inbox category overrides, keyed first by owner and then by the
	// exact message ID. Older workspaces start with no overrides.
	Categories map[string]map[string]string `json:",omitempty"`
	Chats      []Chat
	Prefs      Prefs
	Model      Model
}

type Service struct {
	mu      sync.Mutex
	data    store
	dir     string
	desktop bool
	// Separate locks keep read-only RPCs responsive while an IMAP or
	// completion request is in flight.
	write     sync.Mutex
	authMu    sync.Mutex
	attempt   string
	cancel    context.CancelFunc
	refreshMu sync.Mutex
	transfers transfers
}

func New(dir string, desktop bool) (*Service, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Service{dir: dir, desktop: desktop}
	data, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
	if errors.Is(err, os.ErrNotExist) {
		s.data = example(time.Now())
	} else if err != nil {
		return nil, err
	} else if err = json.Unmarshal(data, &s.data); err != nil {
		return nil, err
	}
	if len(s.data.Accounts) == 0 || s.data.Servers == nil || s.data.Messages == nil {
		return nil, errors.New("无效的邮箱配置")
	}
	return s, nil
}

func id() string {
	var b [12]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Service) read() store {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

func (s *Service) update(fn func(*store)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Work on a deep copy so a failed disk write never changes a live snapshot.
	data, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	var next store
	if err = json.Unmarshal(data, &next); err != nil {
		return err
	}
	fn(&next)
	tmp, err := os.CreateTemp(s.dir, ".workspace-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(next)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(s.dir, "workspace.json")); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (d store) account(email string) (Account, bool) {
	for _, a := range d.Accounts {
		if strings.EqualFold(a.Email, email) {
			return a, true
		}
	}
	return Account{}, false
}

func (s *Service) State(_ context.Context, _ struct{}) Snapshot {
	d := s.read()
	out := Snapshot{GoogleClientID: d.GoogleClientID, Accounts: slices.Clone(d.Accounts), Prefs: d.Prefs, Model: d.Model, Desktop: s.desktop}
	for i, a := range out.Accounts {
		if !a.Local {
			server := d.Servers[a.Email]
			out.Accounts[i].Server = &server
			continue
		}
		for _, m := range d.Messages[a.Email] {
			if m.Folder == "inbox" && m.Unread && d.inboxCategory(a.Email, m) == "inbox" {
				out.Accounts[i].Unread++
			}
			if m.Folder == "drafts" {
				out.Accounts[i].Drafts++
			}
		}
	}
	selected, _ := d.account(d.Prefs.Email)
	for i, p := range d.contacts(selected) {
		out.Contacts = append(out.Contacts, Contact{Name: p.Name, Email: p.Email, Example: i >= len(d.Contacts[selected.Email])})
	}
	// Keep the boot payload independent of the size of old messages.
	for _, chat := range d.Chats {
		// Don't mix demonstration history into a connected mailbox.
		if owner, ok := d.account(chat.Email); !ok || owner.Local != selected.Local {
			continue
		}
		out.Chats = append(out.Chats, Chat{ID: chat.ID, Title: chat.Title, Email: chat.Email})
	}
	return out
}

type Status struct {
	Error string `json:"error"`
}

const diskError = "无法写入本地数据，请检查磁盘空间与文件权限"
const missingAccount = "未找到发件邮箱，请重新选择"

func (s *Service) Preferences(_ context.Context, p Prefs) Status {
	if _, ok := s.read().account(p.Email); !ok {
		return Status{missingAccount}
	}
	if !slices.Contains([]string{"", "system", "zh", "en"}, p.Language) {
		return Status{"Unsupported language"}
	}
	if !slices.Contains([]string{"ivory", "celadon", "mist", "rose", "lilac"}, p.Glaze) {
		return Status{"未知釉色"}
	}
	if s.update(func(d *store) { d.Prefs = p }) != nil {
		return Status{diskError}
	}
	return Status{}
}

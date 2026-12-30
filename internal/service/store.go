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
	Name            string           `json:"name"`
	Email           string           `json:"email"`
	Local           bool             `json:"local"`
	Google          bool             `json:"google,omitempty"` // Legacy account awaiting an app password.
	GmailCategories bool             `json:"gmailCategories,omitempty"`
	Server          *mailbox.Account `json:"server,omitempty"`
	Unread          int              `json:"unread"`
	Drafts          int              `json:"drafts"`
	UnreadByFolder  FolderUnread     `json:"unreadByFolder,omitzero"`
	Folders         []MailFolder     `json:"folders,omitempty"`
}

type FolderUnread struct {
	Subscriptions int `json:"subscriptions,omitempty"`
	Promotions    int `json:"promotions,omitempty"`
	Social        int `json:"social,omitempty"`
	Updates       int `json:"updates,omitempty"`
	Starred       int `json:"starred,omitempty"`
	Junk          int `json:"junk,omitempty"`
	Trash         int `json:"trash,omitempty"`
	Sent          int `json:"sent,omitempty"`
}

type Prefs struct {
	Language          string `json:"language,omitempty"`
	Email             string `json:"email"`
	Glaze             string `json:"glaze"`
	Dark              bool   `json:"dark"`
	Reflow            bool   `json:"reflow,omitempty"`
	MuteNotifications bool   `json:"muteNotifications,omitempty"`
	ListWidth         int    `json:"listWidth,omitempty"`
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
	Name     string `json:"name"`
	Email    string `json:"email"`
	Example  bool   `json:"example"`
	Group    string `json:"group,omitempty"`
	Company  string `json:"company,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Favorite bool   `json:"favorite,omitempty"`
}

type Snapshot struct {
	Accounts []Account `json:"accounts"`
	Contacts []Contact `json:"contacts"`
	Chats    []Chat    `json:"chats"`
	Prefs    Prefs     `json:"prefs"`
	Model    Model     `json:"model"`
	Desktop  bool      `json:"desktop"`
}

type store struct {
	Secrets     map[string]string
	AddressBook []Contact
	Accounts    []Account
	Servers     map[string]mailbox.Account
	CacheIDs    map[string]string
	Messages    map[string][]mailbox.Message `json:"-"` // Immutable, body-free SQLite index.
	cacheFailed map[string]bool
	revision    map[string]uint64
	// Local Inbox category overrides, keyed first by owner and then by the
	// exact message ID. Older workspaces start with no overrides.
	Categories map[string]map[string]string `json:",omitempty"`
	Folders    map[string][]MailFolder      `json:",omitempty"`
	Pins       map[string]map[string]bool   `json:",omitempty"`
	Chats      []Chat
	Prefs      Prefs
	Model      Model
}

type Service struct {
	mu         sync.Mutex
	data       store
	dir        string
	desktop    bool
	accountSet string // Published system.sqlite revision, protected by mu.
	// Separate locks keep read-only RPCs responsive while an IMAP or
	// completion request is in flight.
	write           sync.Mutex
	inflight        sync.Map
	warming         bodyWarmups
	readFlags       sync.Map // (account generation, message) -> tail of pending IMAP Seen changes
	sending         sync.Map // sendKey -> *atomic.Bool, set if this draft is edited in flight.
	accountsChanged chan struct{}
	gmailLookup     gmailLookup
	// OnMail is installed before serving requests. It runs after the SQLite commit, outside locks.
	OnMail    func(MailUpdate)
	transfers transfers
}

func New(dir string, desktop bool) (*Service, error) {
	s := &Service{}
	if err := s.Open(dir, desktop); err != nil {
		return nil, err
	}
	return s, nil
}

// Open initializes a fresh service before its first request. Desktop RPCs
// bind to the receiver before OmniGo determines which instance will run.
func (s *Service) Open(dir string, desktop bool) error {
	if s.dir != "" {
		return errors.New("OmniMail service already open")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	s.dir, s.desktop, s.accountsChanged = dir, desktop, make(chan struct{}, 1)
	var old struct {
		*store
		Contacts   map[string][]Contact // Before the address book was shared.
		Messages   map[string][]mailbox.Message
		AccountSet string
	}
	old.store = &s.data
	data, err := os.ReadFile(filepath.Join(dir, "workspace.json"))
	if errors.Is(err, os.ErrNotExist) {
		if _, err := os.Lstat(s.systemPath()); errors.Is(err, os.ErrNotExist) {
			s.data = example(time.Now())
			old.Messages = s.data.Messages
		} else if err != nil {
			return err
		} else if err := s.loadAccounts(""); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if err = json.Unmarshal(data, &old); err != nil {
		return err
	} else if old.AccountSet != "" {
		if err := s.loadAccounts(old.AccountSet); err != nil {
			return err
		}
	}
	if len(s.data.Accounts) == 0 || s.data.Servers == nil || old.Messages == nil && s.data.CacheIDs == nil {
		return errors.New("无效的邮箱配置")
	}
	if len(old.Contacts) > 0 {
		s.data.mergeContacts(old.Contacts)
	}
	if err := s.initMail(old.Messages); err != nil {
		return err
	}
	// Pre-SQLite mail migration already publishes the workspace in initMail.
	// Otherwise publish the account/contact migrations together, atomically.
	if old.Messages == nil && (old.AccountSet == "" || len(old.Contacts) > 0) {
		if err := s.saveWorkspace(s.data); err != nil {
			return err
		}
	}
	return nil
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
	return s.changeMail("", nil, nil, fn)
}

func (d store) account(email string) (Account, bool) {
	for _, a := range d.Accounts {
		if strings.EqualFold(a.Email, email) {
			return a, true
		}
	}
	return Account{}, false
}

func (d store) gmailCategories(email string) bool {
	a, ok := d.account(email)
	return ok && !a.Local && !a.Google && d.Servers[a.Email].SupportsGmailCategories()
}

// Demo accounts remain on disk and become visible again when no configured
// mailbox remains. The same filtered account list feeds every sender picker.
func (d store) visibleAccounts() []Account {
	all := slices.Clone(d.Accounts)
	if slices.ContainsFunc(all, func(a Account) bool { return !a.Local }) {
		all = slices.DeleteFunc(all, func(a Account) bool { return a.Local })
	}
	return all
}

// Count the entire cached index, independent of the current list page.
// Only the snapshot gets these counts, never the stored account.
func (d store) countMessages(a *Account) {
	var unread, drafts int
	var folders FolderUnread
	a.Folders = slices.Clone(d.Folders[a.Email])
	for i := range a.Folders {
		a.Folders[i].Unread = 0
		a.Folders[i].Rules = slices.Clone(a.Folders[i].Rules)
	}
	for _, m := range d.Messages[a.Email] {
		if m.Folder == "drafts" {
			drafts++
		}
		if !m.Unread {
			continue
		}
		// A local star can overlap any eligible view. IMAP uses its own UIDs.
		if m.Starred && d.inView(a.Email, "starred", m) {
			folders.Starred++
		}
		switch m.Folder {
		case "inbox":
			switch view := d.inboxCategory(a.Email, m); view {
			case "inbox":
				unread++
			case "subscriptions":
				folders.Subscriptions++
			case "promotions":
				folders.Promotions++
			case "social":
				folders.Social++
			case "updates":
				folders.Updates++
			default:
				if i := d.folderIndex(a.Email, view); i >= 0 {
					a.Folders[i].Unread++
				}
			}
		case "sent":
			folders.Sent++
		case "junk":
			folders.Junk++
		case "trash":
			folders.Trash++
		}
	}
	a.Unread, a.Drafts, a.UnreadByFolder = unread, drafts, folders
}

func (s *Service) State(_ context.Context, _ struct{}) Snapshot {
	d := s.read()
	out := Snapshot{Accounts: d.visibleAccounts(), Prefs: d.Prefs, Model: d.Model, Desktop: s.desktop}
	if !slices.ContainsFunc(out.Accounts, func(a Account) bool { return a.Email == out.Prefs.Email }) {
		out.Prefs.Email = out.Accounts[0].Email
	}
	for i, a := range out.Accounts {
		if !a.Local {
			server := d.Servers[a.Email]
			out.Accounts[i].Server = &server
			out.Accounts[i].GmailCategories = d.gmailCategories(a.Email)
		}
		d.countMessages(&out.Accounts[i])
	}
	selected, _ := d.account(out.Prefs.Email)
	out.Contacts = d.contactBook()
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
	if !slices.ContainsFunc(s.read().visibleAccounts(), func(a Account) bool { return a.Email == p.Email }) {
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

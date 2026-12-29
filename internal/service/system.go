package service

import (
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"

	"github.com/herlanai/omnimail/internal/compose"
	"github.com/herlanai/omnimail/internal/mailbox"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	_ "modernc.org/sqlite"
)

// Only connection metadata belongs here. The server serializer respects the
// json:"-" password fields. SecretID is a Keychain lookup key.
type systemAccount struct {
	Revision string `gorm:"primaryKey"`
	Email    string `gorm:"primaryKey"`
	Position int
	Name     string
	Local    bool
	Google   bool
	Server   *mailbox.Account `gorm:"serializer:json"`
	CacheID  string
	SecretID string
}

func (systemAccount) TableName() string { return "accounts" }

// Chat history can contain draft prose, so keep it out of the system database.
type workspace struct {
	AccountSet string
	Contacts   map[string][]compose.Address
	Categories map[string]map[string]string `json:",omitempty"`
	Folders    map[string][]MailFolder      `json:",omitempty"`
	Pins       map[string]map[string]bool   `json:",omitempty"`
	Chats      []Chat
	Prefs      Prefs
	Model      Model
}

func (s *Service) systemPath() string { return filepath.Join(s.dir, "system.sqlite") }

var errSystem = errors.New("无法读取系统邮箱配置")

func (s *Service) withSystem(create bool, fn func(*gorm.DB) error) error {
	name, err := filepath.Abs(s.systemPath())
	if err != nil {
		return err
	}
	if create {
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			if err := f.Close(); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return errSystem
	}
	if err := os.Chmod(name, 0600); err != nil {
		return err
	}
	params := url.Values{"mode": {"rw"}, "_pragma": {"busy_timeout(10000)", "secure_delete(ON)"}, "_txlock": {"immediate"}}
	dsn := (&url.URL{Scheme: "file", Path: name, RawQuery: params.Encode()}).String()
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return err
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if create && !db.Migrator().HasTable(&systemAccount{}) {
		if err := db.Migrator().CreateTable(&systemAccount{}); err != nil {
			return err
		}
	}
	return fn(db)
}

func (s *Service) loadAccounts(revision string) error {
	return s.withSystem(false, func(db *gorm.DB) error {
		var rows []systemAccount
		q := db.Order("position")
		if revision != "" {
			q = q.Where("revision = ?", revision)
		}
		if err := q.Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return errSystem
		}
		// A missing history file can be recovered if the database has
		// exactly one unambiguous revision. Never overwrite it with demos.
		if revision == "" {
			revision = rows[0].Revision
			s.data.Prefs = Prefs{Email: rows[0].Email, Glaze: "ivory"}
		}
		d := &s.data
		d.Accounts = nil
		d.CacheIDs = make(map[string]string)
		d.Secrets = make(map[string]string)
		d.Servers = make(map[string]mailbox.Account)
		for i, row := range rows {
			if row.Revision != revision || row.Position != i || row.Email == "" {
				return errSystem
			}
			d.Accounts = append(d.Accounts, Account{Email: row.Email, Name: row.Name, Local: row.Local, Google: row.Google})
			if row.Server != nil {
				d.Servers[row.Email] = *row.Server
			}
			if row.CacheID != "" {
				d.CacheIDs[row.Email] = row.CacheID
			}
			if row.SecretID != "" {
				d.Secrets[row.Email] = row.SecretID
			}
		}
		s.accountSet = revision
		return nil
	})
}

func (s *Service) saveWorkspace(next store) error {
	publish := func(revision string) error {
		history := workspace{AccountSet: revision, Contacts: next.Contacts, Categories: next.Categories, Pins: next.Pins, Folders: next.Folders,
			Chats: next.Chats, Prefs: next.Prefs, Model: next.Model}
		tmp, err := os.CreateTemp(s.dir, ".workspace-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		err = json.NewEncoder(tmp).Encode(history)
		if err == nil {
			err = tmp.Sync()
		}
		if closeErr := tmp.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		return os.Rename(tmp.Name(), filepath.Join(s.dir, "workspace.json"))
	}
	if s.accountSet != "" && reflect.DeepEqual(next.Accounts, s.data.Accounts) && maps.Equal(next.Servers, s.data.Servers) &&
		maps.Equal(next.CacheIDs, s.data.CacheIDs) && maps.Equal(next.Secrets, s.data.Secrets) {
		return publish(s.accountSet)
	}

	// Stage the new revision in one SQLite transaction. The atomic rename
	// publishes it together with the matching history. A failed rename or
	// crash before publication leaves the previous revision fully readable.
	return s.withSystem(s.accountSet == "", func(db *gorm.DB) error {
		revision := id()
		rows := make([]systemAccount, len(next.Accounts))
		for i, a := range next.Accounts {
			rows[i] = systemAccount{Revision: revision, Position: i, Email: a.Email, Name: a.Name, Local: a.Local, Google: a.Google,
				CacheID: next.CacheIDs[a.Email], SecretID: next.Secrets[a.Email]}
			if server, ok := next.Servers[a.Email]; ok {
				rows[i].Server = &server
			}
		}
		if err := db.CreateInBatches(rows, 64).Error; err != nil {
			return err
		}
		if err := publish(revision); err != nil {
			db.Where("revision = ?", revision).Delete(&systemAccount{})
			return err
		}
		s.accountSet = revision
		// Once committed, cleanup failures must not undo a published edit.
		db.Where("revision <> ?", revision).Delete(&systemAccount{})
		return nil
	})
}

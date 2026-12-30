// Package mailcache stores one account's offline messages in a private SQLite file.
package mailcache

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	_ "modernc.org/sqlite"
)

type DB struct {
	sql    *gorm.DB
	prefix string
}

// POP shares the account file with IMAP. Namespace the primary and foreign
// keys so local-only drafts survive an intervening switch to IMAP.
func (db *DB) POP() *DB { return &DB{sql: db.sql, prefix: "pop3:"} }

type setting struct {
	Key   string `gorm:"primaryKey"`
	Value string `gorm:"not null"`
}

func digest(owner string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(owner)))
}

func Path(root, owner string) string {
	return filepath.Join(root, digest(owner)+".sqlite")
}

var errOwner = errors.New("邮箱数据库与账号不匹配，已停止读写")

// Open never adopts an existing database with missing or incorrect ownership.
// The caller serializes opening and removing each account.
func Open(root, owner string) (*DB, error) {
	if root == "" || strings.TrimSpace(owner) == "" {
		return nil, errOwner
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	file, err := filepath.Abs(Path(root, owner))
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	created := err == nil
	if created {
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errOwner
	}
	if err := os.Chmod(file, 0600); err != nil {
		return nil, err
	}
	params := url.Values{"_pragma": {"busy_timeout(10000)"}, "_txlock": {"immediate"}}
	dsn := (&url.URL{Scheme: "file", Path: file, RawQuery: params.Encode()}).String()
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn}), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	pool, err := conn.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	db := &DB{sql: conn}
	if err := db.init(digest(owner), created); err != nil {
		_ = db.Close()
		if created {
			_ = Remove(root, owner)
		}
		return nil, err
	}
	return db, nil
}

func (db *DB) init(owner string, created bool) error {
	if !created {
		var row setting
		if err := db.sql.Take(&row, "key = ?", "owner").Error; err != nil || row.Value != owner {
			return errOwner
		}
		if !db.sql.Migrator().HasTable(&message{}) || !db.sql.Migrator().HasTable(&attachment{}) {
			return errors.New("邮箱数据库缺少邮件或附件表")
		}
	}
	var journal string
	if err := db.sql.Raw("PRAGMA journal_mode").Scan(&journal).Error; err != nil {
		return err
	}
	if !strings.EqualFold(journal, "wal") {
		if err := db.sql.Raw("PRAGMA journal_mode=WAL").Scan(&journal).Error; err != nil {
			return err
		}
		if !strings.EqualFold(journal, "wal") {
			return errors.New("无法启用邮箱数据库的 WAL 模式")
		}
	}
	if !created {
		// Upgrade pre-summary caches in place, preserving MIME and attachment rows.
		if !db.sql.Migrator().HasColumn(&message{}, "ai_summary") {
			return db.sql.Migrator().AddColumn(&message{}, "AISummary")
		}
		return nil
	}
	return db.sql.Transaction(func(tx *gorm.DB) error {
		if err := tx.Migrator().CreateTable(&setting{}, &message{}, &attachment{}); err != nil {
			return err
		}
		return tx.Create(&setting{Key: "owner", Value: owner}).Error
	})
}

func (db *DB) Close() error {
	pool, err := db.sql.DB()
	if err != nil {
		return err
	}
	return pool.Close()
}

// Remove is called after all handles for this account are closed.
func Remove(root, owner string) error {
	if root == "" || strings.TrimSpace(owner) == "" {
		return errOwner
	}
	file := Path(root, owner)
	var result error
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(file + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, err)
		}
	}
	return result
}

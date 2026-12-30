package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcache"
)

const cacheError = "无法读取此邮箱的本机缓存，请检查磁盘空间与文件权限"

func (d store) localMail(a Account) bool {
	return a.Local || d.Servers[a.Email].Protocol == "pop3"
}

// Keep the old IMAP file name as the stable account file, including for
// POP accounts. The old POP-only file is merged on first open.
func (d store) owner(email, kind string) string {
	return email + "\x00" + d.CacheIDs[email] + "\x00" + kind
}

func (d store) cacheOwner(email string) string {
	return d.owner(email, "imap")
}

func (s *Service) mailRoot() string { return filepath.Join(s.dir, "mail") }

func (s *Service) openCache(d store, email string) (*mailcache.DB, error) {
	db, err := mailcache.Open(s.mailRoot(), d.cacheOwner(email))
	if err == nil && protocol(d.Servers[email]) == "pop3" {
		db = db.POP()
	}
	return db, err
}

func (s *Service) loadIndex(owner string, pop bool) ([]mailbox.Message, error) {
	db, err := mailcache.Open(s.mailRoot(), owner)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if pop {
		db = db.POP()
	}
	return db.List()
}

// Older releases kept POP payloads outside the JSON summary index. Import in
// bounded batches and publish the new workspace only after all accounts have
// committed. Repeating a partial import is safe because message IDs are stable.
func (s *Service) legacyPOPDir(email string) string {
	return filepath.Join(s.dir, "pop", fmt.Sprintf("%x", sha256.Sum256([]byte(email))))
}
func (s *Service) legacyPOPPath(email, message string) string {
	return filepath.Join(s.legacyPOPDir(email), fmt.Sprintf("%x.json", sha256.Sum256([]byte(message))))
}

func (s *Service) importMessages(owner, email string, messages []mailbox.Message) error {
	db, err := mailcache.Open(s.mailRoot(), owner)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, m := range messages {
		m.Full = true
		if strings.HasPrefix(m.ID, "pop-") {
			data, err := os.ReadFile(s.legacyPOPPath(email, m.ID))
			if errors.Is(err, os.ErrNotExist) {
				// Keep UID and flags. The next POP sync can recover missing data.
				m.Full = false
			} else if err != nil {
				return err
			} else {
				var body mailbox.Message
				if json.Unmarshal(data, &body) != nil || body.ID != m.ID {
					return popFileError
				}
				body.Folder, body.Unread, body.Starred = m.Folder, m.Unread, m.Starred
				m = body
				m.Full = true
			}
		}
		if err := db.Apply([]mailbox.Message{m}, nil); err != nil {
			return err
		}
	}
	return nil
}

// Copy one payload at a time. Leave the old DB intact on any failure.
// Stable keys make an interrupted import idempotent.
func (s *Service) mergePOP(d store, email string) error {
	oldOwner := d.owner(email, "pop3")
	if _, err := os.Stat(mailcache.Path(s.mailRoot(), oldOwner)); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	old, err := mailcache.Open(s.mailRoot(), oldOwner)
	if err != nil {
		return err
	}
	defer old.Close()
	rows, err := old.List()
	if err != nil {
		return err
	}
	db, err := mailcache.Open(s.mailRoot(), d.cacheOwner(email))
	if err != nil {
		return err
	}
	defer db.Close()
	for _, row := range rows {
		m, err := old.Get(row.ID)
		if err != nil {
			return err
		}
		if err := db.POP().Apply([]mailbox.Message{m}, nil); err != nil {
			return err
		}
	}
	if err := old.Close(); err != nil {
		return err
	}
	return mailcache.Remove(s.mailRoot(), oldOwner)
}

func (s *Service) initMail(legacy map[string][]mailbox.Message) error {
	d := &s.data
	d.Messages = make(map[string][]mailbox.Message)
	d.cacheFailed = make(map[string]bool)
	d.revision = make(map[string]uint64)
	if d.CacheIDs == nil {
		d.CacheIDs = make(map[string]string)
	}
	for _, a := range d.Accounts {
		if legacy != nil {
			kind := "imap"
			if !a.Local {
				// Before IMAP caching all persisted real mail was local POP
				// data, even if the user has since switched back to IMAP.
				kind = "pop3"
			}
			if items := legacy[a.Email]; len(items) > 0 {
				if err := s.importMessages(d.owner(a.Email, kind), a.Email, items); err != nil {
					return fmt.Errorf("迁移本机邮件失败，原数据已保留: %w", err)
				}
			}
		}
		if !a.Local {
			if err := s.mergePOP(*d, a.Email); err != nil {
				if legacy != nil {
					return fmt.Errorf("迁移本机邮件失败，原数据已保留: %w", err)
				}
				d.cacheFailed[a.Email] = true
				continue
			}
		}
		items, err := s.loadIndex(d.cacheOwner(a.Email), protocol(d.Servers[a.Email]) == "pop3")
		if err != nil {
			// A broken mailbox must not prevent other accounts from opening.
			d.cacheFailed[a.Email] = true
			continue
		}
		d.Messages[a.Email] = items
	}
	if legacy != nil {
		if err := s.saveWorkspace(*d); err != nil {
			return err
		}
		for _, a := range d.Accounts {
			if !a.Local && len(legacy[a.Email]) > 0 {
				_ = os.RemoveAll(s.legacyPOPDir(a.Email))
			}
		}
	}
	return nil
}

func summary(m mailbox.Message) mailbox.Message {
	m.AISummary = nil
	m.Body, m.Markdown, m.HTML, m.RichBody, m.Attachments = "", "", "", "", nil
	return m
}

// Bodies are read only on demand and never share the workspace's JSON clone
// path. The short lock prevents disconnect/reconnect from racing a disk read.
func (s *Service) cachedMessage(d store, email, key string) (mailbox.Message, error) {
	return s.cachedContent(d, email, key, false)
}

func (s *Service) cachedContent(d store, email, key string, bodyFirst bool) (mailbox.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sameAccount(d, s.data, email) {
		return mailbox.Message{}, errors.New(missingAccount)
	}
	db, err := s.openCache(d, email)
	if err != nil {
		return mailbox.Message{}, errors.New(cacheError)
	}
	defer db.Close()
	get := db.Get
	if bodyFirst {
		get = db.GetBody
	}
	m, err := get(key)
	if err != nil || !m.Full {
		return mailbox.Message{}, popFileError
	}
	return m, nil
}

func sameAccount(before, after store, email string) bool {
	_, ok := after.account(email)
	return ok && before.cacheOwner(email) == after.cacheOwner(email) && before.secretID(email) == after.secretID(email)
}

// A change carries only the affected rows. Full=false patches envelope/flags
// while retaining any existing body and attachments in the database.
func (s *Service) changeMail(email string, put []mailbox.Message, remove []string, change func(*store)) error {
	return s.commitMail(email, mailChange{put: put, remove: remove, change: change})
}

type mailChange struct {
	put     []mailbox.Message
	remove  []string
	change  func(*store)
	inbox   *inboxSync
	deleted map[string]string // confirmed source IDs to Trash IDs, empty when removed only
}

func (s *Service) commitMail(email string, batch mailChange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	put, remove, change, inbox := batch.put, batch.remove, batch.change, batch.inbox
	next := s.data
	routed := s.data.routeArrivals(email, put)
	var publish func() error
	if change != nil || len(routed) > 0 {
		data, err := json.Marshal(s.data)
		if err != nil {
			return err
		}
		next = store{}
		if err = json.Unmarshal(data, &next); err != nil {
			return err
		}
		next.cacheFailed = maps.Clone(s.data.cacheFailed)
		publish = func() error { return s.saveWorkspace(next) }
	}
	next.Messages = maps.Clone(s.data.Messages)
	next.revision = maps.Clone(s.data.revision)
	for key, folder := range routed {
		next.classify(email, key, folder)
	}
	if change != nil {
		change(&next)
	}
	if len(put)+len(remove) != 0 || inbox != nil {
		if next.cacheFailed[email] {
			return errors.New(cacheError)
		}
		db, err := s.openCache(s.data, email)
		if err != nil {
			return err
		}
		defer db.Close()
		if inbox != nil {
			err = db.ApplyInbox(put, remove, inbox.source, inbox.advance, publish)
		} else if batch.deleted != nil {
			err = db.ApplyDeletion(put, remove, batch.deleted, publish)
		} else {
			err = db.ApplyWith(put, remove, publish)
		}
		if err != nil {
			return err
		}
		if len(put)+len(remove) > 0 && protocol(next.Servers[email]) == protocol(s.data.Servers[email]) {
			next.Messages[email] = mergeIndex(next.Messages[email], put, remove)
			next.revision[email]++
			if a, ok := next.account(email); ok && next.localMail(a) {
				s.markDraftEdits(email, put)
			}
		}
	} else if publish != nil {
		if err := publish(); err != nil {
			return err
		}
	}
	s.data = next
	return nil
}

func mergeIndex(index, changed []mailbox.Message, remove []string) []mailbox.Message {
	replace := make(map[string]int, len(changed)+len(remove))
	removed := make(map[string]bool, len(remove))
	for _, key := range remove {
		replace[key] = -1
		removed[key] = true
	}
	out := make([]mailbox.Message, 0, len(index)+len(changed))
	for _, m := range changed {
		replace[m.ID] = len(out)
		out = append(out, summary(m))
	}
	for _, m := range index {
		if i, ok := replace[m.ID]; !ok {
			out = append(out, m)
		} else if i >= 0 && m.Full && !removed[m.ID] {
			out[i].Full = true
		}
	}
	slices.SortStableFunc(out, func(a, b mailbox.Message) int { return b.Date.Compare(a.Date) })
	return out
}

var popFileError = errors.New("无法读取本机邮件，请刷新收件箱或在原邮箱查看")

// Bound IPC list payloads without truncating the stored message.
func listSummary(m mailbox.Message) mailbox.Message {
	m = summary(m)
	m.HeaderID, m.ParentIDs = "", nil // Only the open reader needs thread metadata.
	m.From, m.FromName = shorten(m.From, 320), shorten(m.FromName, 180)
	m.To, m.Cc, m.Bcc = shorten(m.To, 420), shorten(m.Cc, 420), shorten(m.Bcc, 420)
	m.Subject, m.Preview = shorten(m.Subject, 420), shorten(m.Preview, 160)
	return m
}

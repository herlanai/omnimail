package mailcache

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"golang.org/x/net/html"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Keep the index independent of MIME content. Full is not part of Message's
// JSON representation and distinguishes a complete empty body from a preview.
type message struct {
	ID        string `gorm:"primaryKey"`
	Date      string `gorm:"not null;index:messages_date,sort:desc"`
	Summary   string `gorm:"not null"`
	Full      bool   `gorm:"not null"`
	Body      string
	HTML      string
	Markdown  string
	RichBody  string
	AISummary string `gorm:"column:ai_summary"` // Local JSON, excluded from List and envelope sync.
}

type attachment struct {
	MessageID string `gorm:"primaryKey"`
	Part      int    `gorm:"primaryKey;autoIncrement:false"`
	Name      string `gorm:"not null"`
	Data      []byte `gorm:"type:blob"`
}

func (row message) decode(prefix string) (mailbox.Message, error) {
	var m mailbox.Message
	if err := json.Unmarshal([]byte(row.Summary), &m); err != nil || m.ID == "" || prefix+m.ID != row.ID {
		return mailbox.Message{}, errors.New("邮件摘要无效")
	}
	m.Body, m.HTML, m.Markdown, m.RichBody = row.Body, row.HTML, row.Markdown, row.RichBody
	m.Full, m.Attachments = row.Full, nil
	m.AISummary = nil
	if row.AISummary != "" && m.Full {
		var summary mailbox.AISummary
		// A damaged optional summary must never prevent reading the email.
		if json.Unmarshal([]byte(row.AISummary), &summary) == nil && summary.Valid() {
			m.AISummary = &summary
		}
	}
	return m, nil
}

// List deliberately excludes the body columns and never reads the BLOB table.
func (db *DB) List() ([]mailbox.Message, error) {
	var rows []message
	q := db.sql.Where("(substr(id, 1, 5) = 'pop3:') = ?", db.prefix != "")
	if err := q.Select("id", "summary", "full").Order("date DESC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	messages := make([]mailbox.Message, 0, len(rows))
	for _, row := range rows {
		m, err := row.decode(db.prefix)
		if err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	return messages, nil
}

func (db *DB) Get(id string) (mailbox.Message, error) {
	return db.get(id, false)
}

// GetBody avoids materializing large BLOBs and their base64 representation
// on the critical path to the first render. SQLite can read length(BLOB)
// from the record header without reading the overflow pages.
func (db *DB) GetBody(id string) (mailbox.Message, error) {
	return db.get(id, true)
}

// PlainText reads just the text of a cached message that fits the summary
// budget. Don't load rich content, attachments or partial messages.
func (db *DB) PlainText(id string, limit int) (string, error) {
	var row message
	err := db.sql.Select("body").Where("id = ? AND full = ? AND length(CAST(body AS BLOB)) <= ?", db.prefix+id, true, limit).Find(&row).Error
	return row.Body, err
}

// Only an inert image marker in the stored, sanitized body authorizes a
// download. Do not materialize attachments or match links in message text.
func (db *DB) HasReaderImage(id, raw string) bool {
	marker := `<img data-reader-image="` + html.EscapeString(raw) + `"`
	var count int64
	err := db.sql.Model(&message{}).
		Where("id = ? AND full = ? AND instr(rich_body, ?) > 0", db.prefix+id, true, marker).
		Count(&count).Error
	return err == nil && count == 1
}

const dateKey = "2006-01-02T15:04:05.000000000"

// UpdateSummary never upserts. A late completion cannot recreate evicted
// mail or replace a newer revision of a draft that reused the same ID.
func (db *DB) UpdateSummary(id string, date time.Time, summary mailbox.AISummary) error {
	if !summary.Valid() {
		return errors.New("邮件摘要无效")
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	result := db.sql.Model(&message{}).
		Where("id = ? AND date = ? AND full = ?", db.prefix+id, date.UTC().Format(dateKey), true).
		UpdateColumn("ai_summary", string(raw))
	if result.Error == nil && result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

// UpdateRichBody replaces just the sanitized display fragment. Never upsert:
// a refresh that raced with eviction cannot recreate a message or its files.
func (db *DB) UpdateRichBody(id, rich string) error {
	if id == "" || rich == "" {
		return errors.New("邮件缺少标识或排版内容")
	}
	result := db.sql.Model(&message{}).Where("id = ? AND full = ?", db.prefix+id, true).
		UpdateColumn("rich_body", rich)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

const InlineFileLimit = 128 << 10

func (db *DB) get(id string, bodyFirst bool) (mailbox.Message, error) {
	var row message
	if err := db.sql.Take(&row, "id = ?", db.prefix+id).Error; err != nil {
		return mailbox.Message{}, err
	}
	m, err := row.decode(db.prefix)
	if err != nil || !m.Full {
		return m, err
	}
	if bodyFirst {
		var files struct{ Count, Bytes int64 }
		if err := db.sql.Model(&attachment{}).Where("message_id = ?", row.ID).
			Select("count(*) AS count, coalesce(sum(length(data)),0) AS bytes").Scan(&files).Error; err != nil {
			return mailbox.Message{}, err
		}
		if files.Count == 0 {
			return m, nil
		}
		if files.Bytes > InlineFileLimit {
			m.AttachmentsDeferred = true
			return m, nil
		}
	}
	var files []attachment
	if err := db.sql.Where("message_id = ?", db.prefix+id).Order("part").Find(&files).Error; err != nil {
		return mailbox.Message{}, err
	}
	for _, file := range files {
		m.Attachments = append(m.Attachments, mailbox.Attachment{Name: file.Name, Data: base64.StdEncoding.EncodeToString(file.Data)})
	}
	return m, nil
}

// Apply deletes first, then upserts in input order. A bad attachment rolls
// back all changes, including deletions and earlier rows in the same batch.
func (db *DB) Apply(put []mailbox.Message, remove []string) error {
	return db.ApplyWith(put, remove, nil)
}

// ApplyWith calls beforeCommit once after every SQL change succeeds. Returning
// an error there rolls back the SQL changes. The callback must not reenter db.
func (db *DB) ApplyWith(put []mailbox.Message, remove []string, beforeCommit func() error) error {
	return db.commit(put, remove, beforeCommit, "", nil, nil)
}

// ApplyInbox updates the delivery checkpoint and the message rows together.
// As with ApplyWith, a failed workspace update rolls back local delivery.
func (db *DB) ApplyInbox(put []mailbox.Message, remove []string, source string, advance func(string) (string, error), beforeCommit func() error) error {
	return db.commit(put, remove, beforeCommit, "inbox:"+db.prefix+source, advance, nil)
}

// ApplyDeletion updates Trash summaries without loading any bodies or files.
// A confirmed IMAP move can change the primary key; local moves keep it.
func (db *DB) ApplyDeletion(put []mailbox.Message, remove []string, deleted map[string]string, beforeCommit func() error) error {
	return db.commit(put, remove, beforeCommit, "", nil, deleted)
}

const deletedPOPKey = "pop3:deleted:"

// POP leaves originals on the server. Keep only the opaque ID after purging
// a local copy so the next sync won't download the same message again.
func (db *DB) DeletedPOP() ([]string, error) {
	var keys []string
	err := db.sql.Model(&setting{}).Where("key LIKE ?", deletedPOPKey+"%").Pluck("key", &keys).Error
	for i, key := range keys {
		keys[i] = strings.TrimPrefix(key, deletedPOPKey)
	}
	return keys, err
}

func (db *DB) prepareDeletion(tx *gorm.DB, remove []string, deleted map[string]string) error {
	var markers []setting
	for _, id := range remove {
		if db.prefix != "" {
			if strings.HasPrefix(id, "pop-") {
				markers = append(markers, setting{Key: deletedPOPKey + id})
			}
			continue
		}
		if dest := deleted[id]; dest != "" {
			if err := tx.Model(&message{}).Where("id = ?", id).UpdateColumn("id", dest).Error; err != nil {
				return err
			}
			if err := tx.Model(&attachment{}).Where("message_id = ?", id).UpdateColumn("message_id", dest).Error; err != nil {
				return err
			}
		}
	}
	if len(markers) > 0 {
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&markers, 250).Error
	}
	return nil
}

func (db *DB) commit(put []mailbox.Message, remove []string, beforeCommit func() error, key string, advance func(string) (string, error), deleted map[string]string) error {
	if len(put) == 0 && len(remove) == 0 && beforeCommit == nil && advance == nil {
		return nil
	}
	return db.sql.Transaction(func(tx *gorm.DB) error {
		if advance != nil {
			var previous setting
			if err := tx.Where("key = ?", key).Find(&previous).Error; err != nil {
				return err
			}
			next, err := advance(previous.Value)
			if err != nil {
				return err
			}
			if next != previous.Value {
				if err := tx.Save(&setting{Key: key, Value: next}).Error; err != nil {
					return err
				}
			}
		}
		if deleted != nil {
			if err := db.prepareDeletion(tx, remove, deleted); err != nil {
				return err
			}
		}
		if db.prefix != "" && len(remove) > 0 {
			remove = slices.Clone(remove)
			for i := range remove {
				remove[i] = db.prefix + remove[i]
			}
		}
		for ids := range slices.Chunk(remove, 500) {
			if err := tx.Where("message_id IN ?", ids).Delete(&attachment{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", ids).Delete(&message{}).Error; err != nil {
				return err
			}
		}
		for _, m := range put {
			if deleted != nil {
				m.Full = false // update only the envelope, retain the stored MIME content
			}
			if err := save(tx, db.prefix, m); err != nil {
				return err
			}
		}
		if beforeCommit != nil {
			return beforeCommit()
		}
		return nil
	})
}

func save(tx *gorm.DB, prefix string, m mailbox.Message) error {
	if m.AttachmentsDeferred {
		return errors.New("不能保存不含附件的阅读副本")
	}
	if m.ID == "" {
		return errors.New("邮件缺少标识")
	}
	// Fixed-width UTC keys sort across time zones and retain nanoseconds.
	row := message{ID: prefix + m.ID, Date: m.Date.UTC().Format(dateKey), Full: m.Full}
	columns := []string{"date", "summary"}
	if m.Full {
		row.Body, row.HTML, row.Markdown, row.RichBody = m.Body, m.HTML, m.Markdown, m.RichBody
		columns = append(columns, "full", "body", "html", "markdown", "rich_body")
		// A confirmed IMAP move may insert a cached message under a new UID.
		if m.AISummary != nil {
			raw, err := json.Marshal(m.AISummary)
			if err != nil {
				return err
			}
			row.AISummary = string(raw)
		}
	}
	files := m.Attachments
	m.AISummary = nil
	m.Body, m.HTML, m.Markdown, m.RichBody, m.Attachments = "", "", "", "", nil
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	row.Summary = string(raw)
	// Flag changes and repeat downloads preserve the latest local summary.
	// Editing the actual source invalidates it in the same transaction.
	updates := clause.AssignmentColumns(columns)
	updates = append(updates, clause.Assignment{Column: clause.Column{Name: "ai_summary"},
		Value: gorm.Expr("CASE WHEN messages.date <> excluded.date OR (excluded.full AND messages.body IS NOT excluded.body) THEN NULL ELSE messages.ai_summary END")})
	upsert := clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: updates}
	if err := tx.Clauses(upsert).Create(&row).Error; err != nil {
		return err
	}
	if !m.Full {
		return nil
	}
	if err := tx.Where("message_id = ?", row.ID).Delete(&attachment{}).Error; err != nil {
		return err
	}
	for i, file := range files {
		data, err := base64.StdEncoding.DecodeString(file.Data)
		if err != nil {
			return errors.New("附件数据无效")
		}
		if err := tx.Create(&attachment{MessageID: row.ID, Part: i, Name: file.Name, Data: data}).Error; err != nil {
			return err
		}
	}
	return nil
}

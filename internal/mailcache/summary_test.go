package mailcache

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"gorm.io/gorm"
)

func TestAISummaryUpgradeAndReopen(t *testing.T) {
	root := t.TempDir()
	db := openCache(t, root, "owner")
	m := example("same-id")
	for _, cache := range []*DB{db, db.POP()} {
		if err := cache.Apply([]mailbox.Message{m}, nil); err != nil {
			t.Fatal(err)
		}
	}
	// Recreate the previous schema with existing messages and attachments.
	if err := db.sql.Exec("ALTER TABLE messages DROP COLUMN ai_summary").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openCache(t, root, "owner")
	matchMessage(t, db, m)
	summary := mailbox.AISummary{
		Text: "会议改至周四下午四点。", Count: 2,
		Links: []mailbox.SummaryLink{{
			Phrase: "周四下午四点", Quote: "Moved to Thursday at 4.",
			Source: &mailbox.SummaryTarget{ID: "parent", HeaderID: "header", Folder: "sent", From: m.From, Date: m.Date.Add(-time.Hour)},
		}},
	}
	if err := db.UpdateSummary(m.ID, m.Date, summary); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openCache(t, root, "owner")
	matchMessage(t, db.POP(), m)
	m.AISummary = &summary
	matchMessage(t, db, m)
	body, err := db.GetBody(m.ID)
	if err != nil || !reflect.DeepEqual(body.AISummary, &summary) {
		t.Fatalf("reader lost summary or links: %+v, %v", body.AISummary, err)
	}

	// A full snapshot written back to the cache must keep the summary
	// separate from the light-weight index and the original MIME payload.
	if err := db.Apply([]mailbox.Message{body}, nil); err != nil {
		t.Fatal(err)
	}
	var envelope string
	if err := db.sql.Raw("SELECT summary FROM messages WHERE id = ?", m.ID).Scan(&envelope).Error; err != nil ||
		strings.Contains(envelope, summary.Text) || strings.Contains(envelope, summary.Links[0].Quote) {
		t.Fatalf("unexpected list envelope: %s, %v", envelope, err)
	}
	rows, err := db.List()
	if err != nil || len(rows) != 1 || rows[0].AISummary != nil {
		t.Fatalf("summary visible in index: %+v, %v", rows, err)
	}
	if err := db.sql.Exec("UPDATE messages SET ai_summary = ? WHERE id = ?", "{broken", m.ID).Error; err != nil {
		t.Fatal(err)
	}
	m.AISummary = nil
	matchMessage(t, db, m)
}

func TestAISummaryLifecycle(t *testing.T) {
	db := openCache(t, t.TempDir(), "owner")
	m := example("full")
	preview := mailbox.Message{ID: "preview", Date: m.Date, Folder: m.Folder}
	if err := db.Apply([]mailbox.Message{m, preview}, nil); err != nil {
		t.Fatal(err)
	}
	summary := mailbox.AISummary{Text: "Current summary", Count: 1}
	save := func(id string, date time.Time) error { return db.UpdateSummary(id, date, summary) }
	if err := save(m.ID, m.Date); err != nil {
		t.Fatal(err)
	}
	m.AISummary = &summary
	for _, err := range []error{save("missing", m.Date), save(preview.ID, m.Date), save(m.ID, m.Date.Add(time.Nanosecond))} {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("unexpected stale summary result: %v", err)
		}
	}
	apply := func(row mailbox.Message) {
		t.Helper()
		if err := db.Apply([]mailbox.Message{row}, nil); err != nil {
			t.Fatal(err)
		}
	}
	row := example(m.ID)
	row.Full, row.Unread, row.Starred = false, false, true
	apply(row)
	m.Unread, m.Starred = row.Unread, row.Starred
	matchMessage(t, db, m)
	row.Full = true
	apply(row)
	matchMessage(t, db, m)
	row.Body = "Edited text"
	apply(row)
	matchMessage(t, db, row)
	if err := save(row.ID, row.Date); err != nil {
		t.Fatal(err)
	}
	if err := db.Apply(nil, []string{row.ID}); err != nil {
		t.Fatal(err)
	}
	if err := save(row.ID, row.Date); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("late summary after deletion: %v", err)
	}
	apply(row)
	matchMessage(t, db, row)
}

package mailcache

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
	"gorm.io/gorm"
)

func openCache(t *testing.T, root, owner string) *DB {
	t.Helper()
	db, err := Open(root, owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func example(id string) mailbox.Message {
	return mailbox.Message{
		ID: id, Folder: "inbox", Subject: "报告", FromName: "作者", From: "author@example.org",
		To: "reader@example.org", Cc: "cc@example.org", Bcc: "bcc@example.org",
		Preview: "Preview", Date: time.Date(2025, 3, 1, 12, 30, 0, 93, time.UTC), Unread: true,
		Body: "Body", Markdown: "**Body**", HTML: "<b>Body</b>", RichBody: "<strong>Body</strong>", Full: true,
		Attachments: []mailbox.Attachment{
			{Name: "同名文件.bin", Data: base64.StdEncoding.EncodeToString([]byte{0, 255, 4, 239, 0})},
			{Name: "同名文件.bin", Data: "YWJj"},
			{Name: "zero.txt", Data: ""},
		},
	}
}

func matchMessage(t *testing.T, db *DB, want mailbox.Message) {
	t.Helper()
	got, err := db.Get(want.ID)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Get(%q) = %+v, %v; want %+v", want.ID, got, err, want)
	}
}

func TestOwnerIsolationAndFileLifecycle(t *testing.T) {
	root := filepath.Join(t.TempDir(), "mail #1 ?")
	const owner = "project/../one@example.invalid"
	const other = "two@example.invalid"
	db := openCache(t, root, owner)
	m := example("same id")
	if err := db.Apply([]mailbox.Message{m}, nil); err != nil {
		t.Fatal(err)
	}
	if path := Path(root, owner); filepath.Dir(path) != root || strings.Contains(path, "example.invalid") || len(filepath.Base(path)) != 64+len(".sqlite") {
		t.Fatal("path is not account scoped")
	}
	var mode string
	var timeout int
	if err := db.sql.Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil || mode != "wal" {
		t.Fatalf("journal mode %q, err %v", mode, err)
	}
	if err := db.sql.Raw("PRAGMA busy_timeout").Scan(&timeout).Error; err != nil || timeout < 1000 {
		t.Fatalf("busy timeout %d, err %v", timeout, err)
	}
	for _, ext := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(Path(root, owner) + ext)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("file %q is missing or too permissive: %v %v", ext, info, err)
		}
	}

	b := openCache(t, root, other)
	if _, err := b.Get(m.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("new account inherited mail or returned the wrong missing-row error")
	}
	m2 := m
	m2.Subject = "other"
	if err := b.Apply([]mailbox.Message{m2}, nil); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, m)
	matchMessage(t, b, m2)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(Path(root, owner), 0644); err != nil {
		t.Fatal(err)
	}
	reopened := openCache(t, root, owner)
	matchMessage(t, reopened, m)
	if info, err := os.Stat(Path(root, owner)); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("existing database permissions were not restored")
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"-wal", "-shm", "-journal"} {
		if err := os.WriteFile(Path(root, owner)+ext, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := Remove(root, owner); err != nil {
			t.Fatal(err)
		}
	}
	for _, ext := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Stat(Path(root, owner) + ext); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("left file %q", ext)
		}
	}
	matchMessage(t, b, m2)
}

func TestUpdateRichBodyOnlyTouchesExistingFullMessage(t *testing.T) {
	db := openCache(t, t.TempDir(), "owner")
	full, other := example("one"), example("two")
	preview := mailbox.Message{ID: "preview", Folder: "inbox", Date: full.Date}
	if err := db.Apply([]mailbox.Message{full, other, preview}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.POP().Apply([]mailbox.Message{full}, nil); err != nil {
		t.Fatal(err)
	}
	updated := full
	updated.RichBody = "<p style=\"background-color:navy;color:white\">Body</p>"
	if err := db.UpdateRichBody(full.ID, updated.RichBody); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"missing", preview.ID} {
		if err := db.UpdateRichBody(id, updated.RichBody); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("unexpected update for %s: %v", id, err)
		}
	}
	matchMessage(t, db, updated)
	matchMessage(t, db, preview)
	matchMessage(t, db, other)
	matchMessage(t, db.POP(), full)
}

func TestListAndFlagUpdates(t *testing.T) {
	db := openCache(t, t.TempDir(), "owner")
	full := example("message-1")
	summary := mailbox.Message{ID: "message-2", Folder: "inbox", Subject: "New", Date: full.Date.Add(time.Nanosecond)}
	incomplete := summary
	incomplete.Body = "Ignore this preview body"
	incomplete.Attachments = []mailbox.Attachment{{Data: "not base64"}}
	if err := db.Apply([]mailbox.Message{full, incomplete}, nil); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, summary)
	rows, err := db.List()
	if err != nil || len(rows) != 2 || rows[0].ID != summary.ID || rows[1].ID != full.ID || rows[0].Full || !rows[1].Full {
		t.Fatalf("wrong summary order or full flags: %+v, %v", rows, err)
	}
	for _, row := range rows {
		if row.Body != "" || row.RichBody != "" || row.HTML != "" || row.Markdown != "" || row.Attachments != nil {
			t.Fatal("list loaded a payload")
		}
	}
	var blobType string
	if err := db.sql.Raw("SELECT typeof(data) FROM attachments WHERE part=0").Scan(&blobType).Error; err != nil || blobType != "blob" {
		t.Fatal("attachment not stored as a separate BLOB")
	}
	edit := rows[1]
	edit.Full, edit.Unread, edit.Starred = false, false, true
	edit.Folder, edit.Warning, edit.Subject = "trash", "warning", "Revised"
	if err := db.Apply([]mailbox.Message{edit}, nil); err != nil {
		t.Fatal(err)
	}
	full.Unread, full.Starred = false, true
	full.Folder, full.Warning, full.Subject = edit.Folder, edit.Warning, edit.Subject
	matchMessage(t, db, full)

	// A full update may explicitly clear both a zero-length body and all attachments.
	edit.Full = true
	if err := db.Apply([]mailbox.Message{edit}, nil); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, edit)
	if err := db.Apply([]mailbox.Message{full}, nil); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, full)
	full.Attachments = full.Attachments[:1]
	full.RichBody = "<p>Replacement</p>"
	if err := db.Apply([]mailbox.Message{full}, nil); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, full)
	edit.Full = false
	if err := db.Apply([]mailbox.Message{edit}, []string{edit.ID, summary.ID, "not-there"}); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, edit)
	if _, err := db.Get(summary.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("removed summary remained present")
	}
	var count int64
	if err := db.sql.Model(&attachment{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("orphaned attachments: %d, %v", count, err)
	}
}

func TestApplyRollback(t *testing.T) {
	db := openCache(t, t.TempDir(), "owner")
	one, two := example("one"), example("two")
	if err := db.Apply([]mailbox.Message{one, two}, nil); err != nil {
		t.Fatal(err)
	}
	bad := example(two.ID)
	bad.Attachments[1].Data = "not base64"
	calls := 0
	fsErr := errors.New("workspace failure")
	beforeCommit := func() error { calls++; return fsErr }
	if err := db.ApplyWith([]mailbox.Message{example("new"), bad}, []string{one.ID}, beforeCommit); err == nil || calls != 0 {
		t.Fatal("failed SQL batch reached callback")
	}
	matchMessage(t, db, one)
	matchMessage(t, db, two)
	if _, err := db.Get("new"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("partial insert survived rollback")
	}
	if err := db.ApplyWith([]mailbox.Message{example("new")}, []string{two.ID}, beforeCommit); !errors.Is(err, fsErr) || calls != 1 {
		t.Fatal("callback failure was not returned")
	}
	matchMessage(t, db, two)
	if _, err := db.Get("new"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("callback failure committed new message")
	}
	if err := db.ApplyWith(nil, nil, func() error { calls++; return nil }); err != nil || calls != 2 {
		t.Fatal("empty batch skipped callback")
	}
	if err := db.Apply([]mailbox.Message{{}}, []string{one.ID}); err == nil {
		t.Fatal("accepted missing message identifier")
	}
	matchMessage(t, db, one)
}

func TestApplyDeletionRollback(t *testing.T) {
	db := openCache(t, t.TempDir(), "owner")
	m := example("pop-item")
	m.Folder = "trash"
	for _, cache := range []*DB{db, db.POP()} {
		if err := cache.Apply([]mailbox.Message{m}, nil); err != nil {
			t.Fatal(err)
		}
	}
	fail := errors.New("workspace failure")
	abort := func() error { return fail }
	dest := example("moved")
	dest.Folder = "trash"
	if err := db.ApplyDeletion([]mailbox.Message{dest}, []string{m.ID}, map[string]string{m.ID: dest.ID}, abort); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if err := db.POP().ApplyDeletion(nil, []string{m.ID}, map[string]string{m.ID: ""}, abort); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	matchMessage(t, db, m)
	matchMessage(t, db.POP(), m)
	if ids, err := db.POP().DeletedPOP(); err != nil || len(ids) != 0 {
		t.Fatal("purged UIDL survived failed workspace update", err)
	}
	if err := db.POP().ApplyDeletion(nil, []string{m.ID}, map[string]string{m.ID: ""}, nil); err != nil {
		t.Fatal(err)
	}
	matchMessage(t, db, m)
	var count int64
	if err := db.sql.Model(&attachment{}).Where("message_id = ?", db.POP().prefix+m.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("orphaned POP attachments", err)
	}
}

func TestRejectsMismatchedOrDamagedDatabase(t *testing.T) {
	root := t.TempDir()
	reject := func(owner string) {
		t.Helper()
		if db, err := Open(root, owner); err == nil {
			db.Close()
			t.Fatal("unexpectedly opened", owner)
		}
	}
	reject("")
	reject("  ")
	db := openCache(t, root, "original")
	if err := db.Apply([]mailbox.Message{example("id")}, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Path(root, "original"))
	if err != nil {
		t.Fatal(err)
	}
	for owner, raw := range map[string][]byte{"copied": b, "broken": []byte("broken sqlite"), "empty": nil} {
		if err := os.WriteFile(Path(root, owner), raw, 0600); err != nil {
			t.Fatal(err)
		}
		reject(owner)
	}
	missing := openCache(t, root, "missing")
	if err := missing.sql.Exec("DELETE FROM settings").Error; err != nil {
		t.Fatal(err)
	}
	if err := missing.Close(); err != nil {
		t.Fatal(err)
	}
	reject("missing")
	db = openCache(t, root, "original")
	if err := db.sql.Exec("UPDATE messages SET summary = ?", "invalid").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := db.List(); err == nil {
		t.Fatal("malformed summary treated as an empty inbox")
	}
	if _, err := db.Get("id"); err == nil {
		t.Fatal("malformed summary exposed a body")
	}
}

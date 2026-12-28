package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestExportMailCopy(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	file := mailbox.Attachment{Name: "note.txt", Data: base64.StdEncoding.EncodeToString([]byte("test file"))}
	m := mailbox.Message{ID: "export", Folder: "inbox", Full: true, Unread: true, Subject: "邮件副本", From: "other@example.com", To: personal, Body: "Hello world", Attachments: []mailbox.Attachment{file}}
	if err := s.changeMail(personal, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	query := MailQuery{Email: personal, Folder: "inbox", ID: m.ID}
	result := s.Export(ctx, query, nil)
	if result.Error != "" || result.Key == "" {
		t.Fatal(result)
	}
	data := s.Download(ctx, Part{Key: result.Key})
	raw, err := base64.StdEncoding.DecodeString(data.Data)
	if err != nil || !data.Done || !bytes.Contains(raw, []byte("Hello world")) || !bytes.Contains(raw, []byte(file.Data)) || !strings.Contains(string(raw), "note.txt") {
		t.Fatal("export missing body or attachment", err)
	}
	if !listed(t, s, personal, "inbox", m.ID, true).Unread {
		t.Fatal("export marked mail read")
	}
	s.desktop = true
	var called bool
	result = s.Export(ctx, query, func(_ context.Context, b []byte) (bool, error) {
		called = bytes.Contains(b, []byte(file.Data))
		return false, nil // user canceled the native sheet
	})
	if !called || result.Done || result.Key != "" || result.Error != "" {
		t.Fatal("canceled export", result)
	}
}

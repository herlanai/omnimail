package service

import (
	"context"
	"errors"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestReaderImageOnlyFetchesStoredMessageSources(t *testing.T) {
	s := letterDemo(t)
	q := ImageQuery{Email: "reader@demo.invalid", Folder: "inbox", ID: "invitation", URL: "https://img.example.org/photo?a=1&b=2"}
	addIMAPFixture(t, s, q.Email, "imap.demo.invalid")
	m := imapFixture(q.Email, q.ID)
	m.RichBody = mailbox.SafeHTML(`<a href="https://img.example.org/link">Link</a><img data-reader-image="https://img.example.org/photo?a=1&amp;b=2" alt="photo">`)
	if err := s.changeMail(q.Email, []mailbox.Message{m, imapFixture(q.Email, "other")}, nil, nil); err != nil {
		t.Fatal(err)
	}
	s = openDemo(t, s.dir)
	for _, other := range []ImageQuery{
		{"other@demo.invalid", q.Folder, q.ID, q.URL},
		{q.Email, "sent", q.ID, q.URL},
		{q.Email, q.Folder, "other", q.URL},
		{q.Email, q.Folder, q.ID, "https://img.example.org/link"},
		{q.Email, q.Folder, q.ID, "https://img.example.org/photo?a=1"},
		{q.Email, q.Folder, q.ID, "http://127.0.0.1/test"},
	} {
		result := s.readerImage(t.Context(), other, func(context.Context, string) (string, error) {
			t.Fatal("requested an image outside the selected message")
			return "", nil
		})
		if result.Error == "" || result.Data != "" {
			t.Fatal("unexpected image result", result)
		}
	}
	result := s.readerImage(t.Context(), q, func(ctx context.Context, raw string) (string, error) {
		if ctx.Err() != nil || raw != q.URL || !s.mu.TryLock() {
			t.Fatal("wrong destination or service locked during download")
		}
		s.mu.Unlock()
		return "image bytes", nil
	})
	if result.Error != "" || result.Data != "image bytes" {
		t.Fatal("did not load image after restart", result)
	}
	result = s.readerImage(t.Context(), q, func(context.Context, string) (string, error) {
		return "", errors.New("private url: " + q.URL)
	})
	if result.Data != "" || result.Error != "图片加载失败" {
		t.Fatal("downloaded bytes were persisted or failure was not redacted", result)
	}
}

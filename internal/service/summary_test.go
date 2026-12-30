package service

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func readSummaryMessage(t *testing.T, s *Service) mailbox.Message {
	t.Helper()
	q := MailQuery{Email: personal, Folder: "inbox", ID: "in-0", Peek: true, Cached: true, BodyFirst: true}
	r := s.Read(t.Context(), q)
	if r.Error != "" || len(r.Messages) != 1 || r.Messages[0].ID != q.ID {
		t.Fatalf("read %s: %d messages, error %q", q.ID, len(r.Messages), r.Error)
	}
	return r.Messages[0]
}

func TestSaveSummaryReopen(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	m := readSummaryMessage(t, s)
	want := &mailbox.AISummary{
		Text: "Meeting moved to Thursday at 4.", Count: 2,
		Links: []mailbox.SummaryLink{{
			Phrase: "Thursday at 4", Quote: "Let's move Tuesday's meeting to Thursday at 4.",
			Source: &mailbox.SummaryTarget{ID: "in-1", HeaderID: "update", Folder: "inbox", From: m.From, Date: m.Date.UTC()},
		}},
	}
	input := SaveSummaryInput{Email: personal, Folder: m.Folder, ID: m.ID, Date: m.Date, Summary: want}
	if r := s.SaveSummary(ctx, input); r.Error != "" {
		t.Fatal(r.Error)
	}
	if got := readSummaryMessage(t, s).AISummary; !reflect.DeepEqual(got, want) {
		t.Fatalf("summary after save: %+v", got)
	}

	for name, change := range map[string]func(*SaveSummaryInput){
		"wrong account":   func(r *SaveSummaryInput) { r.Email = work },
		"unknown account": func(r *SaveSummaryInput) { r.Email = "missing@example.com" },
		"wrong folder":    func(r *SaveSummaryInput) { r.Folder = "sent" },
		"wrong message":   func(r *SaveSummaryInput) { r.ID = "missing" },
		"stale date":      func(r *SaveSummaryInput) { r.Date = r.Date.Add(time.Second) },
		"missing summary": func(r *SaveSummaryInput) { r.Summary = nil },
		"invalid link":    func(r *SaveSummaryInput) { r.Summary.Links = want.Links },
	} {
		t.Run(name, func(t *testing.T) {
			bad := input
			bad.Summary = &mailbox.AISummary{Text: "Should be rejected", Count: 1}
			change(&bad)
			if s.SaveSummary(ctx, bad).Error == "" {
				t.Fatal("accepted an invalid summary request")
			}
		})
	}

	s = openDemo(t, s.dir)
	if got := readSummaryMessage(t, s).AISummary; !reflect.DeepEqual(got, want) {
		t.Fatalf("summary after restart: %+v", got)
	}
	list := s.List(ctx, MailQuery{Email: personal, Folder: m.Folder})
	if list.Error != "" {
		t.Fatal(list.Error)
	}
	for _, row := range list.Messages {
		if row.ID == m.ID {
			if row.AISummary != nil {
				t.Fatal("mail list exposed the saved summary")
			}
			return
		}
	}
	t.Fatal("saved message missing from list")
}

func TestSaveSummaryChunkedUpload(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	m := readSummaryMessage(t, s)
	want := &mailbox.AISummary{Text: strings.Repeat("摘要", 12_000), Count: 1}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	input := SaveSummaryInput{Email: personal, Folder: m.Folder, ID: m.ID, Date: m.Date}
	const chunk = 42 << 10
	for offset := 0; offset < len(raw); offset += chunk {
		data := raw[offset:min(offset+chunk, len(raw))]
		p := s.Upload(ctx, Part{Key: input.Upload, Offset: offset, Data: base64.StdEncoding.EncodeToString(data)})
		if p.Error != "" || p.Key == "" {
			t.Fatalf("upload at %d: %s", offset, p.Error)
		}
		input.Upload = p.Key
	}
	if r := s.SaveSummary(ctx, input); r.Error != "" {
		t.Fatal(r.Error)
	}
	if s.SaveSummary(ctx, input).Error == "" {
		t.Fatal("summary upload token was reusable")
	}
	if got := readSummaryMessage(t, openDemo(t, s.dir)).AISummary; !reflect.DeepEqual(got, want) {
		t.Fatal("chunked summary did not survive restart")
	}
}

func TestSavedSummaryKeepsLargeMessagesReadable(t *testing.T) {
	s := letterDemo(t)
	m := mailbox.Message{ID: "near-limit", Body: "Small text", Attachments: []mailbox.Attachment{{Name: "large.bin"}}}
	base, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	m.Attachments[0].Data = strings.Repeat("A", maxTransfer-len(base))
	m.AISummary = &mailbox.AISummary{Text: "Saved text", Count: 1}
	if got := s.details(m); got.Error != "" || got.Download == "" {
		t.Fatalf("saved summary prevented attachment download: %s", got.Error)
	}
	m.Body += "!"
	if s.details(m).Error == "" {
		t.Fatal("summary bypassed the message size limit")
	}
}

package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
	"github.com/herlanai/omnimail/internal/mailcache"
)

func TestCalendarEvents(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s := openDemo(t, dir)
	overnight := mailcache.CalendarEvent{
		Title: "  飞行  ", Location: "北京", Notes: "出票\n确认",
		Date: "2028-02-29", EndDate: "2028-03-01", Start: "22:30", End: "01:00",
	}
	allDay := mailcache.CalendarEvent{Title: "假期", Date: overnight.Date, EndDate: overnight.Date}
	r := s.SaveEvent(ctx, EventInput{personal, overnight})
	if r.Error != "" || r.Event == nil || r.Event.ID == "" || r.Event.Title != "飞行" {
		t.Fatalf("create: %+v", r)
	}
	overnight = *r.Event
	r = s.SaveEvent(ctx, EventInput{personal, allDay})
	if r.Error != "" || r.Event == nil || r.Event.ID == overnight.ID {
		t.Fatalf("second independent event: %+v", r)
	}
	allDay = *r.Event
	s = openDemo(t, dir)
	day := func(owner, date string, want ...mailcache.CalendarEvent) {
		t.Helper()
		got := s.ListEvents(ctx, CalendarQuery{Email: owner, From: date, To: date})
		if got.Error != "" || !slices.Equal(got.Events, want) {
			t.Fatalf("events on %s for %s = %+v, want %+v", date, owner, got, want)
		}
	}
	day(personal, "2028-02-28")
	day(personal, "2028-02-29", allDay, overnight)
	day(personal, "2028-03-01", overnight)
	day(personal, "2028-03-02")
	day(work, "2028-02-29")
	if s.SaveEvent(ctx, EventInput{work, overnight}).Error != staleEvent ||
		s.DeleteEvent(ctx, EventID{work, overnight.ID}).Error != staleEvent {
		t.Fatal("another mailbox modified an event")
	}
	overnight.Date, overnight.Start, overnight.End = overnight.EndDate, "", ""
	overnight.Location, overnight.Notes = "", ""
	if r := s.SaveEvent(ctx, EventInput{personal, overnight}); r.Error != "" || *r.Event != overnight {
		t.Fatalf("edit: %+v", r)
	}
	day(personal, "2028-02-29", allDay)
	day(personal, "2028-03-01", overnight)
	if r := s.DeleteEvent(ctx, EventID{personal, overnight.ID}); r.Error != "" {
		t.Fatal(r.Error)
	}
	s = openDemo(t, dir)
	if r := s.SaveEvent(ctx, EventInput{personal, overnight}); r.Error != staleEvent {
		t.Fatal("stale edit restored deleted event")
	}
	day(personal, "2028-03-01")
	day(personal, "2028-02-29", allDay)
}

func TestCalendarMessageLinks(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	q := CalendarQuery{Email: personal, MessageID: "in-0"}
	event := mailcache.CalendarEvent{
		Title: "Project", Date: "2027-01-04", EndDate: "2027-01-04",
		MessageID: q.MessageID, Folder: "starred", Subject: "untrusted", Missing: true,
	}
	if s.SaveEvent(ctx, EventInput{work, event}).Error != staleMessage {
		t.Fatal("accepted a different account's message")
	}
	m := imapFixture(work, q.MessageID)
	m.Subject = "Not mine"
	if err := s.changeMail(work, []mailbox.Message{m}, nil, nil); err != nil {
		t.Fatal(err)
	}
	r := s.SaveEvent(ctx, EventInput{personal, event})
	if r.Error != "" || r.Event == nil || r.Event.Folder != "inbox" || r.Event.Missing || r.Event.Subject != "新版首页设计反馈" {
		t.Fatalf("wrong source: %+v, %s", r.Event, r.Error)
	}
	if duplicate := s.SaveEvent(ctx, EventInput{personal, event}); duplicate.Error != alreadyAdded {
		t.Fatalf("duplicate: %+v", duplicate)
	}
	link := *r.Event
	link.MessageID = "in-1"
	if s.SaveEvent(ctx, EventInput{personal, link}).Error != staleEvent {
		t.Fatal("silently changed a linked message")
	}
	if res := s.Action(ctx, ActionInput{Email: personal, Folder: "inbox", ID: q.MessageID, Action: "subscriptions"}); res.Error != "" {
		t.Fatal(res.Error)
	}
	s = openDemo(t, s.dir)
	events := s.ListEvents(ctx, q)
	if events.Error != "" || len(events.Events) != 1 || events.Events[0].Folder != "subscriptions" {
		t.Fatalf("didn't follow the move: %+v", events)
	}
	link = events.Events[0]
	read := s.Read(ctx, MailQuery{Email: personal, Folder: link.Folder, ID: link.MessageID, Peek: true, Cached: true})
	if read.Error != "" || len(read.Messages) != 1 || !read.Messages[0].Unread || read.Messages[0].Subject != link.Subject {
		t.Fatalf("backlink could not open the exact message, or scheduling changed read state: %+v", read)
	}
	if err := s.changeMail(personal, nil, []string{q.MessageID}, nil); err != nil {
		t.Fatal(err)
	}
	events = s.ListEvents(ctx, q)
	if events.Error != "" || len(events.Events) != 1 || !events.Events[0].Missing || events.Events[0].Subject != "" || events.Events[0].Folder != "" {
		t.Fatalf("lost event or substituted another source: %+v", events)
	}
	link.Title = "Rescheduled"
	if r := s.SaveEvent(ctx, EventInput{personal, link}); r.Error != "" || !r.Event.Missing || r.Event.Title != link.Title {
		t.Fatalf("could not edit after losing the message: %+v", r)
	}
}

func TestCalendarValidation(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	valid := mailcache.CalendarEvent{Title: "Review", Date: "2026-12-31", EndDate: "2026-12-31", Start: "14:00", End: "15:00"}
	for i, invalidate := range []func(*mailcache.CalendarEvent){
		func(e *mailcache.CalendarEvent) { e.Title = " " },
		func(e *mailcache.CalendarEvent) { e.Title = strings.Repeat("会", 201) },
		func(e *mailcache.CalendarEvent) { e.Location = "Room\nA" },
		func(e *mailcache.CalendarEvent) { e.Notes = strings.Repeat("x", 4001) },
		func(e *mailcache.CalendarEvent) { e.Date = "2026-02-29" },
		func(e *mailcache.CalendarEvent) { e.EndDate = "2026-12-30" },
		func(e *mailcache.CalendarEvent) { e.End = "" },
		func(e *mailcache.CalendarEvent) { e.Start = "8:30" },
		func(e *mailcache.CalendarEvent) { e.End = "24:00" },
		func(e *mailcache.CalendarEvent) { e.End = e.Start },
		func(e *mailcache.CalendarEvent) { e.End = "13:00" },
		func(e *mailcache.CalendarEvent) { e.MessageID, e.Folder = "in-0", "sent" },
	} {
		e := valid
		invalidate(&e)
		if r := s.SaveEvent(ctx, EventInput{personal, e}); r.Error == "" || r.Event != nil {
			t.Errorf("accepted invalid input %d", i)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if s.SaveEvent(cancelled, EventInput{personal, valid}).Error != actionCanceled ||
		s.SaveEvent(ctx, EventInput{"unknown", valid}).Error != missingAccount ||
		s.ListEvents(ctx, CalendarQuery{Email: personal, From: "2027-01-01", To: "2026-12-31"}).Error != invalidDates {
		t.Fatal("missing calendar request checks")
	}
	if got := s.ListEvents(ctx, CalendarQuery{Email: personal}); got.Error != "" || len(got.Events) != 0 {
		t.Fatalf("invalid requests left calendar events behind: %+v", got)
	}
}

func TestCalendarIMAPStarredSource(t *testing.T) {
	ctx, s := t.Context(), letterDemo(t)
	const email = "calendar@demo.invalid"
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	starred := imapFixture(email, "starred-id")
	starred.Folder, starred.Starred, starred.HeaderID = "starred", true, "same-header"
	inbox := starred
	inbox.Folder, inbox.ID = "inbox", "inbox-id"
	if err := s.changeMail(email, []mailbox.Message{starred, inbox}, nil, nil); err != nil {
		t.Fatal(err)
	}
	e := mailcache.CalendarEvent{Date: "2026-12-31", EndDate: "2026-12-31", Title: "Review", MessageID: starred.ID, Folder: "starred"}
	if result := s.SaveEvent(ctx, EventInput{email, e}); result.Error != "" || result.Event.Folder != "starred" || result.Event.MessageID != starred.ID {
		t.Fatalf("lost IMAP view: %+v", result)
	}
	// An identical Message-ID in a different IMAP folder doesn't prove
	// identity. An expired link must not silently switch to the other UID.
	if err := s.changeMail(email, nil, []string{starred.ID}, nil); err != nil {
		t.Fatal(err)
	}
	got := s.ListEvents(ctx, CalendarQuery{Email: email})
	if got.Error != "" || len(got.Events) != 1 || !got.Events[0].Missing || got.Events[0].MessageID != starred.ID {
		t.Fatalf("replaced an expired IMAP source: %+v", got)
	}
	if status := s.Disconnect(ctx, RemoveInput{Email: email}); status.Error != "" {
		t.Fatal(status.Error)
	}
	addIMAPFixture(t, s, email, "imap.demo.invalid")
	if got := s.ListEvents(ctx, CalendarQuery{Email: email}); got.Error != "" || len(got.Events) != 0 {
		t.Fatalf("reconnecting restored an old account's events: %+v", got)
	}
}

func TestCalendarPagination(t *testing.T) {
	ctx, s := t.Context(), openDemo(t, t.TempDir())
	db, err := s.openCache(s.read(), personal)
	if err != nil {
		t.Fatal(err)
	}
	date := "2027-01-01"
	for i := 100; i >= 0; i-- {
		event := mailcache.CalendarEvent{ID: fmt.Sprintf("%03d", i), Title: "Same", Date: date, EndDate: date}
		if saved, err := db.SaveEvent(event, true); err != nil || !saved {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	q := CalendarQuery{Email: personal, From: date, To: date}
	first := s.ListEvents(ctx, q)
	if first.Error != "" || len(first.Events) != 100 || !first.More || first.Events[0].ID != "000" || first.Events[99].ID != "099" {
		t.Fatalf("invalid first page, %d events, more=%v, error=%q", len(first.Events), first.More, first.Error)
	}
	q.Offset = len(first.Events)
	last := s.ListEvents(ctx, q)
	if last.Error != "" || len(last.Events) != 1 || last.More || last.Events[0].ID != "100" {
		t.Fatalf("invalid last page: %+v", last)
	}
}

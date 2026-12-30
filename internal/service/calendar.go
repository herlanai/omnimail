package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/herlanai/omnimail/internal/mailcache"
)

type CalendarQuery struct {
	Email     string `json:"email"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	MessageID string `json:"messageId,omitempty"`
	Offset    int    `json:"offset,omitempty"`
}

type CalendarResult struct {
	Events []mailcache.CalendarEvent `json:"events"`
	More   bool                      `json:"more,omitempty"`
	Error  string                    `json:"error"`
}

type EventInput struct {
	Email string                  `json:"email"`
	Event mailcache.CalendarEvent `json:"event"`
}

type EventResult struct {
	Event *mailcache.CalendarEvent `json:"event,omitempty"`
	Error string                   `json:"error"`
}

type EventID struct {
	Email string `json:"email"`
	ID    string `json:"id"`
}

const (
	invalidEvent = "请检查日程标题、地点和备注的长度或格式"
	invalidDates = "请检查日程日期和起止时间"
	alreadyAdded = "这封邮件已加入日程，请刷新后查看"
	staleEvent   = "日程已删除或不属于当前邮箱，请刷新后重试"
)

// Serialize short local operations with cache changes and account removal.
// No credentials, mail fetch, or network write lock are needed.
func (s *Service) calendar(ctx context.Context, email string, fn func(*mailcache.DB, string) string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return actionCanceled
	}
	a, ok := s.data.account(email)
	if !ok {
		return missingAccount
	}
	if s.data.cacheFailed[a.Email] {
		return cacheError
	}
	db, err := s.openCache(s.data, a.Email)
	if err != nil {
		return cacheError
	}
	defer db.Close()
	return fn(db, a.Email)
}

// These are inclusive local calendar dates and wall times. In particular,
// an all-day event has no timestamp to shift when the time zone changes.
func validDate(date string) bool {
	t, err := time.Parse(time.DateOnly, date)
	return err == nil && t.Year() > 0
}

func validClock(clock string) bool {
	_, err := time.Parse("15:04", clock)
	return err == nil && len(clock) == 5
}

func (s *Service) ListEvents(ctx context.Context, q CalendarQuery) CalendarResult {
	// Keep even a full page of maximum-length notes below the 4 MiB
	// desktop response limit, including JSON string escaping.
	const pageSize = 100
	if q.Offset < 0 || q.From != "" && !validDate(q.From) || q.To != "" && (!validDate(q.To) || q.From > q.To) {
		return CalendarResult{Error: invalidDates}
	}
	var out CalendarResult
	out.Error = s.calendar(ctx, q.Email, func(db *mailcache.DB, email string) string {
		events, err := db.CalendarEvents(q.From, q.To, q.MessageID, q.Offset, pageSize+1)
		if err != nil {
			return cacheError
		}
		if len(events) > pageSize {
			events = events[:pageSize]
			out.More = true
		}
		s.data.eventSources(email, events)
		out.Events = events
		return ""
	})
	return out
}

func (d store) eventSources(email string, events []mailcache.CalendarEvent) {
	linked := make(map[string]*mailcache.CalendarEvent)
	for i := range events {
		e := &events[i]
		e.Folder, e.Subject, e.Missing = "", "", e.MessageID != ""
		if e.Missing {
			linked[e.MessageID] = e
		}
	}
	if len(linked) == 0 {
		return
	}
	for _, m := range d.Messages[email] {
		if e := linked[m.ID]; e != nil {
			folder := m.Folder
			if folder == "inbox" {
				folder = d.inboxCategory(email, m)
			}
			if d.inView(email, folder, m) {
				e.Folder, e.Subject, e.Missing = folder, shorten(m.Subject, 420), false
			}
		}
	}
}

func (s *Service) SaveEvent(ctx context.Context, r EventInput) EventResult {
	e := r.Event
	e.Title, e.Location, e.Notes = strings.TrimSpace(e.Title), strings.TrimSpace(e.Location), strings.TrimSpace(e.Notes)
	if e.Title == "" || utf8.RuneCountInString(e.Title) > 200 || utf8.RuneCountInString(e.Location) > 300 ||
		utf8.RuneCountInString(e.Notes) > 4000 || strings.ContainsAny(e.Title+e.Location, "\r\n\x00") || strings.ContainsRune(e.Notes, 0) {
		return EventResult{Error: invalidEvent}
	}
	timed := e.Start != "" || e.End != ""
	if !validDate(e.Date) || !validDate(e.EndDate) || e.Date > e.EndDate ||
		timed && (!validClock(e.Start) || !validClock(e.End) || e.Date == e.EndDate && e.Start >= e.End) {
		return EventResult{Error: invalidDates}
	}
	var out EventResult
	out.Error = s.calendar(ctx, r.Email, func(db *mailcache.DB, email string) string {
		create := e.ID == ""
		if create {
			if e.MessageID != "" && s.data.localIndex(email, e.Folder, e.MessageID) < 0 {
				return staleMessage
			}
			e.ID = id()
		}
		saved, err := db.SaveEvent(e, create)
		if err != nil {
			return diskError
		}
		if !saved {
			if create {
				return alreadyAdded
			}
			return staleEvent
		}
		events := []mailcache.CalendarEvent{e}
		s.data.eventSources(email, events)
		out.Event = &events[0]
		return ""
	})
	return out
}

func (s *Service) DeleteEvent(ctx context.Context, r EventID) Status {
	return Status{Error: s.calendar(ctx, r.Email, func(db *mailcache.DB, _ string) string {
		deleted, err := db.DeleteEvent(r.ID)
		if err != nil {
			return diskError
		}
		if !deleted {
			return staleEvent
		}
		return ""
	})}
}

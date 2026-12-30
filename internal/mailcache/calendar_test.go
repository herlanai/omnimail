package mailcache

import (
	"slices"
	"testing"

	"github.com/herlanai/omnimail/internal/mailbox"
)

func TestCalendarLazySchema(t *testing.T) {
	db := openCache(t, t.TempDir(), "local")
	message := example("invite")
	if err := db.Apply([]mailbox.Message{message}, nil); err != nil {
		t.Fatal(err)
	}
	event := CalendarEvent{ID: "one", Date: "2027-04-20", EndDate: "2027-04-20", Title: "Dinner", MessageID: message.ID}
	if events, err := db.CalendarEvents("", "", message.ID, 0, 100); err != nil || len(events) != 0 || db.sql.Migrator().HasTable(&event) {
		t.Fatalf("opening mail should not create a calendar: %+v, %v", events, err)
	}
	marked := event
	marked.Folder, marked.Subject, marked.Missing = "ignored", "not stored", true
	if saved, err := db.SaveEvent(marked, true); err != nil || !saved {
		t.Fatalf("first save = %v, %v", saved, err)
	}
	matchMessage(t, db, message)
	if err := db.Apply(nil, []string{message.ID}); err != nil {
		t.Fatal(err)
	}
	got, err := db.POP().CalendarEvents("", "", "", 0, 100)
	if err != nil || !slices.Equal(got, []CalendarEvent{event}) {
		t.Fatalf("calendar changed on eviction or protocol switch: %+v, %v", got, err)
	}
}

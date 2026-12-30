package mailcache

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Events belong to the account, independent of the current mail protocol.
// Keep only the opaque source ID, even if a refresh evicts the message.
// Folder and subject are resolved from the current index by the service.
type CalendarEvent struct {
	ID        string `json:"id,omitempty" gorm:"primaryKey"`
	Title     string `json:"title"`
	Date      string `json:"date" gorm:"index"`
	EndDate   string `json:"endDate"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Location  string `json:"location"`
	Notes     string `json:"notes"`
	MessageID string `json:"messageId,omitempty" gorm:"uniqueIndex:calendar_source,where:message_id <> ''"`
	Folder    string `json:"folder,omitempty" gorm:"-"`
	Subject   string `json:"subject,omitempty" gorm:"-"`
	Missing   bool   `json:"missing,omitempty" gorm:"-"`
}

func (db *DB) CalendarEvents(from, to, messageID string, offset, limit int) ([]CalendarEvent, error) {
	if !db.sql.Migrator().HasTable(&CalendarEvent{}) {
		return nil, nil
	}
	q := db.sql
	if messageID != "" {
		q = q.Where("message_id = ?", messageID)
	}
	if from != "" {
		q = q.Where("end_date >= ?", from)
	}
	if to != "" {
		q = q.Where("date <= ?", to)
	}
	var events []CalendarEvent
	err := q.Order("date, start, end_date, end, title, id").Offset(offset).Limit(limit).Find(&events).Error
	return events, err
}

// Do not upsert. An edit cannot resurrect a deleted event or change its
// source, and repeated clicks on the same message must not create copies.
func (db *DB) SaveEvent(event CalendarEvent, create bool) (bool, error) {
	// A reader lookup on an older database must not trigger a migration.
	// Create the table and its unique index together on the first save.
	if !db.sql.Migrator().HasTable(&CalendarEvent{}) {
		if !create {
			return false, nil
		}
		err := db.sql.Transaction(func(tx *gorm.DB) error {
			if err := tx.Migrator().CreateTable(&CalendarEvent{}); err != nil {
				return err
			}
			return tx.Create(&event).Error
		})
		return err == nil, err
	}
	if create {
		r := db.sql.Clauses(clause.OnConflict{DoNothing: true}).Create(&event)
		return r.RowsAffected == 1, r.Error
	}
	r := db.sql.Where("id = ? AND message_id = ?", event.ID, event.MessageID).Select("*").Updates(&event)
	return r.RowsAffected == 1, r.Error
}

func (db *DB) DeleteEvent(id string) (bool, error) {
	if !db.sql.Migrator().HasTable(&CalendarEvent{}) {
		return false, nil
	}
	r := db.sql.Where("id = ?", id).Delete(&CalendarEvent{})
	return r.RowsAffected == 1, r.Error
}

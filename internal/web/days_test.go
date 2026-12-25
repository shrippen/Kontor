package web

import (
	"testing"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/history"
)

// A day is that of the owner's clock: 23:30 UTC is tomorrow in Berlin, and the
// day the clock goes back has 25 hours.
func TestDayName(t *testing.T) {
	berlin := time.FixedZone("Berlin", 3600)
	now := time.Date(2026, 12, 24, 0, 30, 0, 0, berlin)
	for want, at := range map[string]time.Time{
		"Heute":      time.Date(2026, 12, 23, 23, 5, 0, 0, time.UTC),
		"Gestern":    time.Date(2026, 12, 23, 0, 10, 0, 0, berlin),
		"22.12.2026": time.Date(2026, 12, 22, 22, 59, 0, 0, time.UTC),
	} {
		if got := dayName(i18n.German, now, at); got != want {
			t.Errorf("%v is %q, want %q", at, got, want)
		}
	}
	if got := dayName(i18n.Lang("en"), now, now.AddDate(0, 0, -2)); got != "2026-12-22" {
		t.Error(got)
	}
}

// Lines of one day are together, and stay in order.
func TestDays(t *testing.T) {
	row := func(id int64, at time.Time) historyRow {
		return historyRow{Line: history.Line{Entry: history.Entry{Change: model.Change{ID: id, Created: at}}}}
	}
	noon := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
	got := days([]historyRow{row(4, noon), row(3, noon.Add(-12*time.Hour)), row(2, noon.Add(-13*time.Hour)), row(1, noon.AddDate(0, 0, -3))})
	if len(got) != 3 || len(got[0].Rows) != 2 || got[1].Rows[0].ID != 2 || got[2].Rows[0].ID != 1 {
		t.Errorf("%+v", got)
	}
}

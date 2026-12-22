package settings

import (
	"testing"
	"time"
)

func TestHoursNext(t *testing.T) {
	const h = time.Hour
	night, late := Hours{From: 2 * h, Till: 6 * h}, Hours{From: 23 * h, Till: h}
	for name, c := range map[string]struct {
		hours      Hours
		now        time.Duration
		wait, left time.Duration
	}{
		"before":         {night, h, h, 4 * h},
		"begins":         {night, 2 * h, 0, 4 * h},
		"within":         {night, 5 * h, 0, h},
		"ends":           {night, 6 * h, 20 * h, 4 * h},
		"over midnight":  {late, 23*h + 30*time.Minute, 0, 90 * time.Minute},
		"after midnight": {late, 30 * time.Minute, 0, 30 * time.Minute},
		"by day":         {late, 12 * h, 11 * h, 2 * h},
	} {
		now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(c.now)
		if wait, left := c.hours.Next(now); wait != c.wait || left != c.left {
			t.Errorf("%s: wait %v, left %v, want %v, %v", name, wait, left, c.wait, c.left)
		}
	}
}

func TestCheckHours(t *testing.T) {
	const folders = "inbox: /in\nlibrary: /lib\ntrash: /trash\n"
	for text, want := range map[string]Hours{
		"":                               {From: 2 * time.Hour, Till: 6 * time.Hour},
		"check_hours: \"\"\n":            {},
		"check_hours: \"23:30-04:00\"\n": {From: 23*time.Hour + 30*time.Minute, Till: 4 * time.Hour},
		"check_hours: 1:00 - 2:15\n":     {From: time.Hour, Till: 2*time.Hour + 15*time.Minute},
	} {
		if set, err := load(t, folders+text); err != nil || set.CheckHours != want {
			t.Errorf("%q: %v %v, want %v", text, set.CheckHours, err, want)
		}
	}
	for _, text := range []string{"night", "02:00", "02:00-25:00", "02:00-02:00"} {
		if _, err := load(t, folders+"check_hours: \""+text+"\"\n"); err == nil {
			t.Errorf("%q is taken", text)
		}
	}
}

// The hours follow the clock on the days it is put forward or back.
func TestHoursSummertime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	night := Hours{From: 2 * time.Hour, Till: 6 * time.Hour}
	for name, c := range map[string]struct {
		now        time.Time
		wait, left time.Duration
	}{
		"forward":     {time.Date(2027, 3, 28, 5, 0, 0, 0, berlin), 0, time.Hour},
		"back":        {time.Date(2027, 10, 31, 5, 30, 0, 0, berlin), 0, 30 * time.Minute},
		"back, after": {time.Date(2027, 10, 31, 6, 0, 0, 0, berlin), 20 * time.Hour, 4 * time.Hour},
	} {
		if wait, left := night.Next(c.now); wait != c.wait || left != c.left {
			t.Errorf("%s: wait %v, left %v, want %v, %v", name, wait, left, c.wait, c.left)
		}
	}
}

package settings

import (
	"fmt"
	"strings"
	"time"
)

// Hours is a part of each day, e.g. from 02:00 to 06:00; it may span
// midnight. From equal to Till is none.
type Hours struct{ From, Till time.Duration } // since midnight

const day = 24 * time.Hour

var defaultHours = Hours{From: 2 * time.Hour, Till: 6 * time.Hour}

// UnmarshalText reads "02:00-06:00"; "" is none.
func (h *Hours) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*h = Hours{}
		return nil
	}
	from, till, _ := strings.Cut(string(text), "-")
	first, err := clock(from)
	if err != nil {
		return err
	}
	last, err := clock(till)
	if err != nil {
		return err
	}
	if first == last {
		return fault(faultHours, fmt.Errorf("need two different times, got %q", text), "check_hours")
	}
	*h = Hours{From: first, Till: last}
	return nil
}

func clock(text string) (time.Duration, error) {
	at, err := time.Parse("15:04", strings.TrimSpace(text))
	if err != nil {
		return 0, fault(faultHours, fmt.Errorf("need hours such as 02:00-06:00, got %q", text), "check_hours")
	}
	return time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute, nil
}

// Off says whether there are no hours at all.
func (h Hours) Off() bool { return h.From == h.Till }

// Next says how long to wait at now for the hours to begin, 0 within them,
// and how long they last from then on.
func (h Hours) Next(now time.Time) (wait, left time.Duration) {
	last := 0 // the day the hours end, counted from the one they begin
	if h.Till <= h.From {
		last = 1
	}
	// Those of yesterday may still run; those of today may be over.
	for begin := -1; ; begin++ {
		from, till := at(now, begin, h.From), at(now, begin+last, h.Till)
		if !now.Before(till) {
			continue
		}
		if now.Before(from) {
			return from.Sub(now), till.Sub(from)
		}
		return 0, till.Sub(now)
	}
}

// at is a time of the clock some days after now's, also on a day that is
// not 24 hours long.
func at(now time.Time, days int, clock time.Duration) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day()+days, 0, int(clock.Minutes()), 0, 0, now.Location())
}

// String writes the hours as in kontor.yaml.
func (h Hours) String() string {
	if h.Off() {
		return ""
	}
	clock := func(at time.Duration) string {
		return fmt.Sprintf("%02d:%02d", int(at.Hours()), int(at.Minutes())%60)
	}
	return clock(h.From) + "-" + clock(h.Till)
}

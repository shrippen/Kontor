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
		return fmt.Errorf("need two different times, got %q", text)
	}
	*h = Hours{From: first, Till: last}
	return nil
}

func clock(text string) (time.Duration, error) {
	at, err := time.Parse("15:04", strings.TrimSpace(text))
	if err != nil {
		return 0, fmt.Errorf("need hours such as 02:00-06:00, got %q", text)
	}
	return time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute, nil
}

// Off says whether there are no hours at all.
func (h Hours) Off() bool { return h.From == h.Till }

// Next says how long to wait at now for the hours to begin, 0 within them,
// and how long they last from then on.
func (h Hours) Next(now time.Time) (wait, left time.Duration) {
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := now.Sub(midnight)
	long := (h.Till - h.From + day) % day
	in := (since - h.From + day) % day // since the hours began last
	if in < long {
		return 0, long - in
	}
	return day - in, long
}

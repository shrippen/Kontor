package menu

import (
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// world counts how often each number is asked for, on a clock of its own.
type world struct {
	*Service
	t      *testing.T
	mark   *repos.Mark
	time   time.Time
	takes  time.Duration // each count of the maintenance
	unsure string
	need   Need
	asked  int
	found  int
	broken error
}

func newWorld(t *testing.T) *world {
	d := testkit.Database(t)
	w := &world{t: t, mark: repos.NewMark(d), time: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), found: 3, need: Roughly}
	pulse := repos.NewPulse(d)
	t.Cleanup(func() { pulse.Close() })
	fixed := func(n int) Counter { return func() (model.Count, error) { return model.Count{All: n}, nil } }
	w.Service = New(pulse, Sources{Inbox: []Counter{fixed(2), fixed(5)}, News: []Counter{fixed(4)}, Health: []Counter{fixed(1)},
		Upkeep: []Counter{func() (model.Count, error) {
			w.asked++
			w.time = w.time.Add(w.takes)
			return model.Count{All: w.found}, w.broken
		}}, Books: func() (map[string]model.Count, error) {
			return map[string]model.Count{"Novels": {All: 10}, "Plays": {All: 20}}, nil
		}, Unsure: func() string { return w.unsure }})
	w.now = func() time.Time { return w.time }
	return w
}

// wants asks for the maintenance and says how many counts there were by then.
func (w *world) wants(what string, upkeep, asked int) {
	w.t.Helper()
	got, err := w.Counts(w.need)
	if err != nil || got.Inbox.All != 7 || got.News.All != 4 || got.Health.All != 1 || got.Upkeep.All != upkeep+30 || got.Books["Plays"].All != 20 || w.asked != asked {
		w.t.Errorf("%s: %+v after %d counts, %v; want %d after %d", what, got, w.asked, err, upkeep, asked)
	}
}

func TestCounts(t *testing.T) {
	w := newWorld(t)
	w.wants("first", 3, 1)
	w.found = 8
	w.wants("nothing written", 3, 1)
	if err := w.mark.Set("a"); err != nil {
		t.Fatal(err)
	}
	w.wants("written", 8, 2)
	w.unsure = "Novels"
	w.wants("a scan began", 8, 3)
	w.time = w.time.Add(24 * time.Hour)
	w.wants("another day", 8, 4)

	w.broken = errors.New("broken")
	w.unsure = ""
	if _, err := w.Counts(w.need); err == nil {
		t.Error("a count that failed is no number")
	}
}

// Beside a scan, which writes all the time, a slow count is not repeated for
// each page; the last write still counts.
func TestCalm(t *testing.T) {
	w := newWorld(t)
	w.takes = quick
	w.wants("quick", 3, 1)
	w.found = 4
	if err := w.mark.Set("0"); err != nil {
		t.Fatal(err)
	}
	w.takes = 5 * quick
	w.wants("a quick count is made after each write", 4, 2)
	w.found = 9
	if err := w.mark.Set("a"); err != nil {
		t.Fatal(err)
	}
	w.wants("at once", 4, 2)
	w.need = Exactly
	w.wants("at once, for the page that lists them", 9, 3)
	w.need, w.found = Roughly, 11
	if err := w.mark.Set("b"); err != nil {
		t.Fatal(err)
	}
	w.wants("at once again", 9, 3)
	w.time = w.time.Add(time.Second)
	w.wants("a second later", 11, 4)
}

package health

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// post is what a test of the report sends and finds.
type post struct {
	*world
	happened model.Happened
	waiting  int
	spans    [][2]time.Time
	sent     []string // bodies
	broken   error
}

// day is a time of December 2026; the 28th is a Monday.
func day(d, hour, minute int) time.Time {
	return time.Date(2026, 12, d, hour, minute, 0, 0, time.Local)
}

func newPost(t *testing.T, every model.ReportEvery) *post {
	t.Helper()
	p := &post{world: newWorld(t), waiting: 1}
	p.now = day(28, 12, 0)
	p.restart(every)
	p.tell()
	return p
}

// restart is a new service on the same database.
func (p *post) restart(every model.ReportEvery) {
	parts := p.parts
	parts.Every = every
	parts.Send = func(_ context.Context, _, body string) error {
		if p.broken == nil {
			p.sent = append(p.sent, body)
		}
		return p.broken
	}
	parts.From.Happened = func(from, to time.Time) (model.Happened, error) {
		p.spans = append(p.spans, [2]time.Time{from, to})
		return p.happened, nil
	}
	parts.From.Waiting = []func() (model.Count, error){func() (model.Count, error) { return model.Count{All: p.waiting}, nil }}
	p.Service = New(parts)
	p.Service.now = func() time.Time { return p.now }
}

func (p *post) tell() {
	p.t.Helper()
	if err := p.Tell(p.t.Context()); err != nil && !errors.Is(err, p.broken) {
		p.t.Fatal(err)
	}
}

// at sets the clock, tells and checks how many went so far.
func (p *post) at(now time.Time, sent int) {
	p.t.Helper()
	p.now = now
	p.tell()
	if len(p.sent) != sent {
		p.t.Fatalf("at %v: %d sent, want %d", now, len(p.sent), sent)
	}
}

// Switched on, the period begins then; a daily report goes at 8:00.
func TestDaily(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	if len(p.sent) != 0 {
		t.Fatal("sent when switched on")
	}
	p.at(day(29, 7, 59), 0)
	p.at(day(29, 8, 0), 1)
	p.at(day(29, 23, 0), 1)
	p.at(day(30, 8, 0), 2)

	want := [][2]time.Time{{day(28, 11, 59), day(29, 7, 59)}, {day(29, 7, 59), day(30, 7, 59)}}
	for i, span := range p.spans {
		if !span[0].Equal(want[i][0]) || !span[1].Equal(want[i][1]) {
			t.Errorf("span %d: %v", i, span)
		}
	}
}

// A weekly report goes on Mondays.
func TestWeekly(t *testing.T) {
	p := newPost(t, model.ReportWeekly)
	for d := 29; d <= 34; d++ { // 34 December is 3 January
		p.at(day(d, 9, 0), 0)
	}
	p.at(day(35, 8, 0), 1)
	p.at(day(36, 8, 0), 1)
}

// A time without anything to tell sends nothing and is done with.
func TestEmptyPeriod(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.waiting = 0
	p.at(day(29, 8, 0), 0)
	p.waiting = 1
	p.at(day(29, 9, 0), 0)
	p.at(day(30, 8, 0), 1)
	if from := p.spans[len(p.spans)-1][0]; !from.Equal(day(29, 7, 59)) {
		t.Errorf("from %v", from)
	}
}

// A restart before the report neither loses it nor sends it early; one after it
// does not send it again.
func TestRestart(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.restart(model.ReportDaily)
	p.at(day(29, 7, 0), 0)
	p.at(day(29, 8, 0), 1)
	p.restart(model.ReportDaily)
	p.at(day(29, 8, 1), 1)
	p.at(day(30, 8, 0), 2)
}

// Off at the time: one report for all that was missed, at the next start, and
// none again the same day.
func TestMissed(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.restart(model.ReportDaily)
	if err := p.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.at(day(31, 7, 59), 1)
	p.at(day(31, 8, 0), 1)
	p.at(day(32, 8, 0), 2)
	if from := p.spans[0][0]; !from.Equal(day(28, 11, 59)) {
		t.Errorf("from %v", from)
	}
}

// What could not be sent is tried again an hour later, and after a restart.
func TestSendFails(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.broken = errors.New("refused")
	p.at(day(29, 8, 0), 0)

	p.broken = nil
	p.at(day(29, 8, 59), 0)
	p.at(day(29, 9, 0), 1)
	if from := p.spans[len(p.spans)-1][0]; !from.Equal(day(28, 11, 59)) {
		t.Errorf("from %v", from)
	}
}

// Without an address nothing is sent; with one, all since then goes.
func TestNoAddress(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	send := p.parts.Send
	p.parts.Send = nil
	p.at(day(29, 8, 0), 0)
	if got, err := p.Preview(); err != nil || got.Sending || got.Body == "" {
		t.Errorf("%+v, %v", got, err)
	}
	p.parts.Send = send
	p.at(day(29, 8, 1), 1)
}

// Switched off and on again, the period begins anew.
func TestSwitchedOn(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.restart("")
	p.at(day(30, 8, 0), 0)
	p.restart(model.ReportDaily)
	p.at(day(33, 12, 0), 0)
	p.at(day(34, 8, 0), 1)
	if from := p.spans[0][0]; !from.Equal(day(33, 11, 59)) {
		t.Errorf("from %v", from)
	}
}

// From daily to weekly the next one waits for Monday and holds all since the
// last.
func TestDailyToWeekly(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.at(day(29, 8, 0), 1)
	p.restart(model.ReportWeekly)
	p.at(day(30, 8, 0), 1)
	p.at(day(35, 8, 0), 2)
	if from := p.spans[len(p.spans)-1][0]; !from.Equal(day(29, 7, 59)) {
		t.Errorf("from %v", from)
	}
}

// 8:00 stays 8:00 when the clocks change.
func TestSummerTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	for _, mark := range []time.Time{time.Date(2027, 3, 27, 8, 0, 0, 0, berlin), time.Date(2027, 10, 30, 8, 0, 0, 0, berlin)} {
		if got := nextReport(model.ReportDaily, mark); got.Hour() != reportHour || got.Day() != mark.Day()+1 {
			t.Errorf("after %v: %v", mark, got)
		}
	}
}

// The report counts, names the first ten and tells the warnings in words.
func TestDigest(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	for i := range 12 {
		p.happened.Albums = append(p.happened.Albums, "Ann – "+strconv.Itoa(i))
	}
	p.happened.Completed = []string{"Ann – Part"}
	p.happened.Replaced = []string{"Ann – Old", "Ann – Older"}
	p.happened.Books = []string{"Bob – Sea"}
	p.happened.Failed = []string{"Mist", "Rain"}
	p.waiting = 3
	p.Scanned(model.HealthScan{}, errors.New("/secret/path is gone"))
	p.at(day(29, 8, 0), 1)

	lines := strings.Split(p.sent[0], "\n")
	for _, want := range []string{"12 neue Alben", "- Ann – 9", "und 2 weitere", "Ein Album ergänzt", "- Ann – Part",
		"2 Alben ersetzt", "Ein neues Hörbuch", "- Bob – Sea",
		"3 warten im Eingang", "2 Änderungen gescheitert", "- Rain", "Warnungen:", "- Eine Bibliothek wurde nicht gelesen"} {
		if !slices.Contains(lines, want) {
			t.Errorf("no %q in\n%s", want, p.sent[0])
		}
	}
	if slices.Contains(lines, "- Ann – 10") || strings.Contains(p.sent[0], "secret") {
		t.Error(p.sent[0])
	}

	got, err := p.Preview()
	if err != nil || got.Body != p.sent[0] || !got.Last.Equal(day(29, 8, 0)) || !got.Next.Equal(day(30, 8, 0)) || got.Title != "Kontor: Tagesbericht" {
		t.Errorf("%+v, %v", got, err)
	}
}

// After a start the report waits for the disks to be measured, which follows the
// backup: else it warns of an old one that is about to be renewed. If that
// hangs, it goes all the same.
func TestFirstWaits(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.restart(model.ReportDaily)
	p.at(day(31, 12, 0), 0)
	if err := p.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.at(day(31, 12, 1), 1)

	p.restart(model.ReportDaily) // and nothing is measured
	p.at(day(32, 8, 0), 1)
	p.at(day(32, 8, 30), 2)
}

// A mark that cannot be kept after sending does not send the report again; it is
// noted once it can be.
func TestMarkLost(t *testing.T) {
	d := testkit.Database(t)
	p := newPost(t, model.ReportDaily)
	p.parts.Store = repos.NewHealth(d)
	p.restart(model.ReportDaily)
	p.Measure(t.Context())
	p.tell()
	exec := func(query string) {
		t.Helper()
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER full BEFORE INSERT ON health_notes WHEN new.name = 'report:until'
		BEGIN SELECT RAISE(ABORT, 'full'); END`)

	for hour := 8; hour < 11; hour++ {
		p.now = day(29, hour, 0)
		if err := p.Tell(t.Context()); err == nil {
			t.Error("no error at", p.now)
		}
	}
	if len(p.sent) != 1 {
		t.Fatalf("%d sent", len(p.sent))
	}
	exec("DROP TRIGGER full")
	p.at(day(29, 11, 0), 1)
	p.restart(model.ReportDaily)
	p.Measure(t.Context())
	p.at(day(29, 12, 0), 1)
}

// A change that ends as the report is made, not yet to be seen, is in the next.
func TestLateChange(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	ended := day(29, 7, 59).Add(59 * time.Second)
	visible := day(29, 8, 0).Add(time.Second)
	named := 0
	p.parts.From.Happened = func(from, to time.Time) (model.Happened, error) {
		if !p.now.Before(visible) && !ended.Before(from) && ended.Before(to) {
			named++
			return model.Happened{Albums: []string{"Late"}}, nil
		}
		return model.Happened{}, nil
	}
	p.at(day(29, 8, 0), 1)
	p.at(day(30, 8, 0), 2)
	p.at(day(31, 8, 0), 3)
	if named != 1 {
		t.Errorf("named %d times", named)
	}
}

// A report sent just after midnight for what was missed is the one of that day.
func TestOnceADay(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.at(day(31, 0, 0).Add(time.Second), 1)
	p.at(day(31, 8, 0), 1)
	p.at(day(32, 8, 0), 2)
}

// A clock that lags at the start, and is set right soon, moves no mark: the
// same day would have a second report.
func TestClockBehind(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	p.at(day(29, 8, 0), 1)
	p.restart(model.ReportDaily)
	p.at(day(1, 0, 0), 1)
	p.at(day(1, 0, 5), 1)
	if err := p.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.at(day(29, 9, 0), 1)
}

// After a standby the last measuring is old: the report waits for the next one,
// which follows the backup.
func TestStandbyWaits(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	if err := p.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.slept = func(from, to time.Time) time.Duration { return to.Sub(from) } // all the time since
	p.at(day(31, 12, 0), 0)
	p.at(day(31, 12, 59), 0)
	if err := p.Measure(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.at(day(31, 13, 0), 1)

	p.at(day(33, 8, 0), 1) // and if none comes, it goes all the same
	p.at(day(33, 9, 30), 2)
}

// A mark ahead of the clock, which was wrong, does not silence the report.
func TestClockAhead(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	if err := p.parts.Store.SetNote(reportMark, day(90, 0, 0).Unix()); err != nil {
		t.Fatal(err)
	}
	p.at(day(29, 8, 0), 0)
	p.at(day(30, 8, 0), 1)
}

// The clock that was wrong may be set while the mark still lies ahead: the mark
// is then an hour before the new time, not the time first seen.
func TestClockSetMeanwhile(t *testing.T) {
	p := newPost(t, model.ReportDaily)
	if err := p.parts.Store.SetNote(reportMark, day(90, 0, 0).Unix()); err != nil {
		t.Fatal(err)
	}
	// Only an hour passes, whatever the clock says.
	p.slept = func(from, to time.Time) time.Duration { return max(to.Sub(from)-time.Hour, 0) }
	p.at(day(1, 10, 0), 0)
	p.at(day(29, 9, 0), 0)
	p.at(day(30, 8, 0), 1)
}

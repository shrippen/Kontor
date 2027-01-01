// The report tells once a day or a week what came in, what waits, what failed
// and what the page on health warns of.
//
//	mark ─────── events ───────┬─ first 8:00 on a later day ─► send ─► mark = now
//	(end of the last period)   └─ Kontor was off then: at its next start
//
// A period ends reportLag before the report: a change gets its time before it
// is committed, so one ending just then is not yet seen.
package health

import (
	"context"
	"strconv"
	"strings"
	"time"

	"kontor/internal/i18n"
	"kontor/internal/model"
)

const (
	// reportHour is when the report goes, local time; a weekly one on reportDay.
	reportHour = 8
	reportDay  = time.Monday
	// reportRetry is when a report that could not be sent is tried again.
	reportRetry = time.Hour
	// reportLag is by how much a period ends before now, more than a commit takes.
	reportLag = time.Minute
	// reportWait is how long after a start the report waits for the disks to be
	// measured; longer than cmd/kontor waits for the first copy of the database.
	reportWait = 15 * time.Minute
	// wakeWait is the same after a standby: longer than cmd/kontor leaves between
	// two copies of the database, each of which it measures after.
	wakeWait = 75 * time.Minute
	// staleAfter is how much standby since a measuring makes it too old to tell of.
	staleAfter = 2 * time.Hour
	// clockWait is how long a mark must lie ahead before it counts as wrong: a
	// clock that lags at the start is set right sooner.
	clockWait = time.Hour
	// reportNames is how many a list names; the rest are only counted.
	reportNames = 10
	// reportLang is that of all messages: no browser asks for them.
	reportLang = i18n.German
)

// Names in health_notes, in seconds; 0: none.
const (
	reportMark = "report:until" // end of the last period, sent or empty
	reportSent = "report:sent"
)

// Preview is what the page shows of the report.
type Preview struct {
	Every   model.ReportEvery // "": off
	Sending bool              // there is an address to send to
	Title   string
	Body    string    // of the next report as of now; "": nothing to tell
	Next    time.Time // may be past: it goes at the next try
	Last    time.Time // zero: none was sent
}

// Tell sends the report once it is due. Call it often. Its mark moves only when
// the report went, or there was nothing to tell.
func (s *Service) Tell(ctx context.Context) error {
	now := s.now()
	if s.began.IsZero() {
		s.began = now
	}
	if !s.unnoted.IsZero() {
		return s.note()
	}
	mark, err := s.when(reportMark)
	if err != nil {
		return err
	}
	end := now.Add(-reportLag)
	if mark, err = s.rightMark(mark, now); err != nil {
		return err
	}
	switch {
	case s.parts.Every == "" && !mark.IsZero():
		return s.parts.Store.SetNote(reportMark, 0) // switched on again, it begins then
	case s.parts.Every == "":
		return nil
	case mark.IsZero():
		return s.parts.Store.SetNote(reportMark, end.Unix())
	case now.Before(s.due(mark, now)):
		return nil
	case s.parts.Send == nil, now.Sub(s.tried) < reportRetry, s.early(now):
		return nil
	}
	s.tried = now

	body, err := s.digest(mark, end)
	if err != nil {
		return err
	}
	if body == "" {
		return s.parts.Store.SetNote(reportMark, end.Unix())
	}
	if err := s.parts.Send(ctx, s.title(), body); err != nil {
		return err
	}
	s.unnoted = now
	return s.note()
}

// rightMark moves a mark that stays ahead of the clock back to when that was
// first seen: it was set while the clock was wrong. Until then it is left, and
// no report is due.
func (s *Service) rightMark(mark, now time.Time) (time.Time, error) {
	if !mark.After(now) {
		s.ahead = time.Time{}
		return mark, nil
	}
	if s.ahead.IsZero() {
		s.ahead = now
	}
	// The time passed, not that the clock shows: it may have been set since.
	passed := now.Round(0).Sub(s.ahead.Round(0)) - s.slept(s.ahead, now)
	if passed < clockWait {
		return mark, nil
	}
	mark = now.Add(-passed - reportLag)
	return mark, s.parts.Store.SetNote(reportMark, mark.Unix())
}

// note keeps that the report of the time in unnoted went. Until that is
// written, none is sent: it would be the same again.
func (s *Service) note() error {
	if err := s.parts.Store.SetNote(reportMark, s.unnoted.Add(-reportLag).Unix()); err != nil {
		return err
	}
	if err := s.parts.Store.SetNote(reportSent, s.unnoted.Unix()); err != nil {
		return err
	}
	s.unnoted = time.Time{}
	return nil
}

// early says whether the report waits for the disks to be measured, after a
// start or a standby: the measuring follows the copy of the database, and an
// old one would be warned of that is about to be renewed. If either hangs, it
// waits no longer than reportWait or wakeWait.
func (s *Service) early(now time.Time) bool {
	at := s.measured.Load()
	switch {
	case at == nil:
		return now.Sub(s.began) < reportWait
	case s.slept(*at, now) < staleAfter:
		s.waiting = time.Time{}
		return false
	case s.waiting.IsZero():
		s.waiting = now
	}
	return now.Sub(s.waiting) < wakeWait
}

// sleptBetween is how long the machine stood by between two times of time.Now:
// only the clock on the wall goes on meanwhile.
func sleptBetween(from, to time.Time) time.Duration {
	return to.Round(0).Sub(from.Round(0)) - to.Sub(from)
}

// due is when the report after the mark goes: that was set reportLag before
// its report, whose day counts.
func (s *Service) due(mark, now time.Time) time.Time {
	return nextReport(s.parts.Every, mark.Add(reportLag).In(now.Location()))
}

// Preview reads the database alone.
func (s *Service) Preview() (out Preview, err error) {
	out = Preview{Every: s.parts.Every, Sending: s.parts.Send != nil}
	if out.Every == "" {
		return out, nil
	}
	if out.Last, err = s.when(reportSent); err != nil {
		return out, err
	}
	mark, err := s.when(reportMark)
	if err != nil {
		return out, err
	}
	now := s.now()
	if mark.IsZero() {
		mark = now.Add(-reportLag) // the run has yet to set it
	}
	out.Title, out.Next = s.title(), s.due(mark, now)
	out.Body, err = s.digest(mark, now.Add(time.Second)) // with this second
	return out, err
}

// nextReport is the first time to report on a day after that of the mark: one a
// day at most. Built from the date, so that 8:00 stays 8:00 over a change of
// the clocks.
func nextReport(every model.ReportEvery, mark time.Time) time.Time {
	year, month, day := mark.Date()
	for later := 1; ; later++ {
		at := time.Date(year, month, day+later, reportHour, 0, 0, 0, mark.Location())
		if every == model.ReportDaily || at.Weekday() == reportDay {
			return at
		}
	}
}

// when is the time of a note; zero: none.
func (s *Service) when(note string) (time.Time, error) {
	unix, _, err := s.parts.Store.Note(note)
	if err != nil || unix == 0 {
		return time.Time{}, err
	}
	return time.Unix(unix, 0), nil
}

func (s *Service) title() string {
	return i18n.T(reportLang, "report.title."+string(s.parts.Every))
}

// digest is the text of the report on a time; "" if there is nothing to tell.
func (s *Service) digest(from, to time.Time) (string, error) {
	happened, err := s.parts.From.Happened(from, to)
	if err != nil {
		return "", err
	}
	var waiting model.Count
	for _, count := range s.parts.From.Waiting {
		one, err := count()
		if err != nil {
			return "", err
		}
		waiting = waiting.Plus(one)
	}
	warnings, err := s.warned()
	if err != nil {
		return "", err
	}

	lines := named(nil, "report.albums", happened.Albums)
	lines = named(lines, "report.completed", happened.Completed)
	lines = named(lines, "report.replaced", happened.Replaced)
	lines = named(lines, "report.books", happened.Books)
	if waiting.All > 0 {
		lines = append(lines, counted("report.waiting", waiting.All))
	}
	lines = named(lines, "report.failed", happened.Failed)
	if s.parts.From.Plugins != nil {
		if n := s.parts.From.Plugins(); n > 0 {
			lines = append(lines, counted("report.plugins", n))
		}
	}
	if len(warnings) > 0 {
		lines = append(lines, i18n.T(reportLang, "report.warnings"))
		lines = append(lines, warnings...)
	}
	return strings.Join(lines, "\n"), nil
}

// named adds how many there are and the first of them.
func named(lines []string, key string, names []string) []string {
	if len(names) == 0 {
		return lines
	}
	lines = append(lines, counted(key, len(names)))
	for _, name := range names[:min(len(names), reportNames)] {
		lines = append(lines, "- "+name)
	}
	if more := len(names) - reportNames; more > 0 {
		lines = append(lines, i18n.T(reportLang, "watch.notify.more", more))
	}
	return lines
}

// warned are the warnings of the page on health in its words.
func (s *Service) warned() (out []string, err error) {
	var r Report
	if err := s.urgent(&r); err != nil {
		return nil, err
	}
	add := func(key string, n int) {
		if n > 0 {
			out = append(out, "- "+counted(key, n))
		}
	}
	add("health.alert.low", r.LowDisks())
	add("health.alert.unchecked", len(r.Unchecked))
	add("health.alert.scan", r.FailedScans())
	add("care.notover", r.NotOver.Count)

	for _, one := range []struct {
		is  bool
		key string
	}{{r.BackupOld, "health.alert.backup"}, {r.CopyOld, "health.alert.copy"}, {r.InMemory, "health.memory"}} {
		if one.is {
			out = append(out, "- "+i18n.T(reportLang, one.key))
		}
	}
	return out, nil
}

// counted is the text of a number, which has one of its own for one.
func counted(key string, n int) string {
	if n == 1 {
		return i18n.T(reportLang, key+".one")
	}
	return i18n.T(reportLang, key, strconv.Itoa(n))
}

package books

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Unready is what keeps a preview from being taken in, whichever book it is of.
type Unready string

const (
	UnreadyRefused   Unready = "held"      // the library cannot be written, see Refused
	UnreadyUnchecked Unready = "unchecked" // nobody looked since the start of Kontor
)

// checked is what a library answered when asked whether it can be written; nil: it
// was not asked yet.
type checked struct{ why string }

func (c *checked) state() Unready {
	switch {
	case c == nil:
		return UnreadyUnchecked
	case c.why != "":
		return UnreadyRefused
	}
	return ""
}

// check keeps what the library answered. While another writes, what was known stays.
func (l *shelf) check(err error) error {
	switch {
	case errors.Is(err, change.ErrBusy):
	case err != nil:
		l.checked.Store(&checked{why: err.Error()})
	default:
		l.checked.Store(&checked{})
	}
	return err
}

// recheck asks each library whether it can be written, for the pages. While read-only
// nothing is taken in anyway.
func (s *Service) recheck() {
	if s.in == nil || !s.in.Queue.Serving() {
		return
	}
	for _, name := range s.names {
		if lib := s.shelves[name]; lib.Changes != nil {
			_ = lib.check(lib.Changes.TryWritable()) // kept for the page
		}
	}
}

// AskRecheck queues a new look where the page says that a library takes nothing in: the
// cause may be gone, or another wrote when Kontor started.
func (s *Service) AskRecheck() {
	unready := func(name string) bool { return s.shelves[name].checked.Load().state() != "" }
	if s.in == nil || !s.in.Queue.Serving() || !slices.ContainsFunc(s.names, unready) || s.in.Queue.Busy(askRecheck, "") {
		return
	}
	// A full queue: the next page asks again.
	_ = s.in.Queue.Add(jobs.Job{Kind: askRecheck, Run: func(context.Context) error { s.recheck(); return nil }})
}

// Refused says why libraries cannot be written: "Novels: the disk is read-only".
func (s *Service) Refused() (out []string) {
	for _, name := range s.names {
		if last := s.shelves[name].checked.Load(); last.state() == UnreadyRefused {
			out = append(out, name+": "+last.why)
		}
	}
	return out
}

// Stage says whose turn the book is; the list of the inbox and the start page go by it.
// A preview Kontor made for itself is none to click on while something holds the book.
func (a Arrival) Stage() model.Stage {
	held := a.Held()
	switch {
	case a.Storing || a.Building || a.Moving:
		return model.StageWorking
	case a.Problem != "" || a.Open != 0 || a.Failed != nil:
		return model.StageYours
	case a.Change != nil && held == "" && a.Mix == nil && a.Writes && a.Unready == "":
		return model.StageReady
	case a.Change == nil && a.Asking, held != "" && a.onward(held):
		return model.StageWorking
	}
	return model.StageYours
}

// onward says whether what holds a book goes away without the owner. In doubt it does
// not: a full disk is tried again and again, but only he can make room.
//
//	next, moving                       with the next look
//	scan                               with the next scan, unless the last one failed
//	unread                             if its files are only to be read once more
//	the length, or no answer to that   until Audible is asked no more than daily
func (a Arrival) onward(held model.BookHeld) bool {
	if !a.Writes {
		return false
	}
	switch held {
	case model.HeldNext, model.HeldMoving:
		return true
	case model.HeldScan:
		return !a.unscanned
	case model.HeldUnread:
		return a.Flaw == "" && !a.Again && !a.Unchaptered
	case model.HeldAsk, model.HeldAway, model.HeldBusy, model.HeldAnswer:
		failures := noted(a.WaitingBook).Failures
		return a.Asks && pauseAfter(failures) < askLongest-askEarly
	}
	return false
}

// scanFailed says whether the last scan of any library did: each may hold every book.
func (s *Service) scanFailed() bool {
	for _, name := range s.names {
		if now, err := s.Progress(name); err != nil || now.Err != "" {
			return true
		}
	}
	return false
}

// Unsure names what the counts hang on that is not in the database: the libraries
// whose hints a scan has yet to complete, see Partial, the Blocks, and for the inbox,
// see Stage, how the last scans ended, whether the libraries can be written, and what
// the queues have done so far.
func (s *Service) Unsure() string {
	var out []any
	for _, name := range s.names {
		lib := s.shelves[name]
		if s.Partial(name) {
			out = append(out, name)
		}
		if found := lib.blocks.Load(); found != nil && len(*found) > 0 {
			out = append(out, *found)
		}
		if s.in != nil {
			now, _ := s.Progress(name)
			out = append(out, now.Err, lib.checked.Load().state())
		}
	}
	if s.in != nil {
		out = append(out, s.in.Queue.Changes(), s.in.Asks.Changes())
	}
	return fmt.Sprintf("%q", out)
}

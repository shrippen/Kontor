// Package history shows the changes and takes them back (A-02). A page reads
// only the database; what needs the disk is queued.
//
//	Page ─► entry: state, kind, later change ─► button or reason
//	AskUndo / AskRetry ─► jobs ─► change.Undo / change.Retry
//
// What lies in the trash is in trash.go.
package history

import (
	"cmp"
	"context"
	"strconv"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// pageSize is how many changes a page of the history lists.
const pageSize = 50

const (
	runUndo  jobs.Kind = "history.undo"
	runRetry jobs.Kind = "history.retry"
)

var (
	// ErrNoChange means there is no change of this number.
	ErrNoChange = repos.ErrNoChange
	// ErrReadOnly means nothing is taken back now: the read-only switch is on.
	ErrReadOnly = model.ErrReadOnly
	// ErrNotNow means the change is not one this can be done with.
	ErrNotNow = model.Unavailable("not possible with this change")
)

// Action is what the owner may do with a change.
type Action string

const (
	ActionNone  Action = ""
	ActionUndo  Action = "undo"
	ActionRetry Action = "retry"
)

// Why is why a change cannot be taken back; the texts of the pages are
// history.why.<why>.
type Why string

const (
	whyPlanned Why = "planned"
	whyRunning Why = "running"
	whyCut     Why = "cut" // it was interrupted
	whyUndone  Why = "undone"
	whyFailed  Why = "failed"
	whyUndo    Why = "undo"    // it is an undo itself
	whyLater   Why = "later"   // Other wrote the album since
	whyOpen    Why = "open"    // Other, of the same album, is not over
	whyLibrary Why = "library" // kontor.yaml no longer names its library
)

// Entry is a change as the pages show it.
type Entry struct {
	model.Change
	Deed    change.Deed // of an undo that of the change it takes back
	Lane    string      // an inbox folder went to, or ""
	Name    string      // of the album or book as the change says it, or ""
	By      string      // whose it is, or ""
	View    []change.StepView
	Action  Action // ActionNone while read-only or while one waits
	Why     Why    // why there is no undo, else ""
	Other   int64  // the change Why speaks of, or 0
	Waiting bool   // an undo or retry waits or runs
	Failed  string // why the last undo or retry asked for failed, or ""
}

// Service lists the changes of all libraries and has them taken back by the
// service of their own.
type Service struct {
	libraries change.Libraries
	log       *repos.Changes
	queue     *jobs.Queue

	counts *jobs.Queue // see UseCounts; nil: nothing is counted
	seen   counted
}

// New returns the service; log is that of the music.
func New(libraries change.Libraries, log *repos.Changes, queue *jobs.Queue) *Service {
	s := &Service{libraries: libraries, log: log, queue: queue}
	s.resumes()
	return s
}

// Writes says whether changes can be taken back now.
func (s *Service) Writes() bool { return s.queue.Serving() }

// Of lists the changes of a folder of the music, latest end first.
func (s *Service) Of(folder string) ([]Line, error) {
	ids, err := s.log.OfFolder(folder)
	if err != nil {
		return nil, err
	}
	lines, err := s.alone(ids)
	if err != nil {
		return nil, err
	}
	return lines, s.causes(lines)
}

// NotOver tells of the changes that go back and are not back yet, are stuck or were
// interrupted.
func (s *Service) NotOver() (model.NotOver, error) { return s.log.NotOver() }

// Failed tells, by library, of the albums and books whose newest change failed.
func (s *Service) Failed() (map[string]model.NotOver, error) { return s.log.Failed() }

// Happened names what came in and what failed in a time, in all libraries.
func (s *Service) Happened(from, to time.Time) (model.Happened, error) {
	return s.log.Happened(from, to)
}

// Entry returns one change with its steps and what may be done with it.
func (s *Service) Entry(id int64) (Entry, error) { return s.entry(id, nil) }

// entry is Entry; writers, of a list, is as repos.Writers gives it, else nil.
func (s *Service) entry(id int64, writers map[string]int64) (Entry, error) {
	// The queue first: a job that ends meanwhile must not leave the page
	// without its result. A failed retry counts before a failed undo.
	key := keyOf(id)
	waiting := s.queue.Busy(runUndo, key) || s.queue.Busy(runRetry, key)
	failed := cmp.Or(s.queue.Err(runRetry, key), s.queue.Err(runUndo, key))

	c, err := s.log.Get(id)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Change: c, View: change.View(c)}
	if err := s.told(&e); err != nil {
		return Entry{}, err
	}

	action := ActionRetry
	if s.orphaned(c) {
		e.Why = whyLibrary
	} else if c.State != model.StateStuck {
		action = ActionUndo
		if e.Why, e.Other, err = s.refusal(c, writers); err != nil {
			return Entry{}, err
		}
	}

	// Read as undone, the undo is over, whatever the queue said before.
	e.Waiting = waiting && c.State != model.StateUndone
	if e.Why != "" {
		return e, nil // over by now: an old failure is of no interest
	}

	if failed != nil {
		e.Failed = failed.Error()
	}
	if !e.Waiting && s.queue.Serving() {
		e.Action = action
	}
	return e, nil
}

// orphaned says whether a change that could be taken back, now or later, has
// no library any more that could.
func (s *Service) orphaned(c model.Change) bool {
	_, err := s.libraries.Of(c)
	return err != nil && (c.State.Open() || c.State == model.StateApplied)
}

// refusal says why a change cannot be taken back, as far as the database
// tells; change.Undo also looks at the files.
func (s *Service) refusal(c model.Change, writers map[string]int64) (Why, int64, error) {
	switch c.State {
	case model.StatePlanned:
		return whyPlanned, 0, nil
	case model.StateRunning, model.StateReverting:
		if c.Cut {
			return whyCut, 0, nil
		}
		return whyRunning, 0, nil
	case model.StateUndone:
		return whyUndone, 0, nil
	case model.StateFailed:
		return whyFailed, 0, nil
	}
	if c.Kind == model.ChangeUndo {
		return whyUndo, 0, nil
	}

	log := s.log.Of(c.Library)
	for _, folder := range []string{c.Folder, c.Replaces} {
		if folder == "" {
			continue
		}
		open, _, err := log.FolderBusy(folder)
		if err != nil || open != 0 {
			return whyOpen, open, err
		}
		if c.Kind != model.ChangeMove {
			continue
		}
		// A book in this one would go back with it.
		if open, _, err = log.BelowBusy(folder); err != nil || open != 0 {
			return whyOpen, open, err
		}
	}

	return outdated(log, c, writers)
}

// outdated is refusal for what came later. Where the files alone decide nothing does:
// the page that asks names it.
func outdated(log *repos.Changes, c model.Change, writers map[string]int64) (Why, int64, error) {
	if c.Kind.ByFiles() {
		return "", 0, nil
	}
	look := log.Later
	last := func(folder string) bool { return writers[folder] == 0 || writers[folder] == c.ID }
	if writers != nil && last(c.Folder) && last(c.Replaces) {
		look = log.LaterTaken
	}
	later, err := look(c)
	if err != nil || later != 0 {
		return whyLater, later, err
	}
	return "", 0, nil
}

// Newer returns the change that had better go back before this one, or 0.
func (s *Service) Newer(e Entry) (int64, error) {
	return s.log.Of(e.Library).Newer([]model.Change{e.Change})
}

// AskUndo queues taking an applied change back.
func (s *Service) AskUndo(id int64) error { return s.ask(id, ActionUndo, runUndo) }

// AskRetry queues another try to take a stuck change back.
func (s *Service) AskRetry(id int64) error { return s.ask(id, ActionRetry, runRetry) }

// ask queues the job if the change allows the action now. Asked twice, the one
// that waits does it.
func (s *Service) ask(id int64, action Action, kind jobs.Kind) error {
	if !s.queue.Serving() {
		return ErrReadOnly
	}
	e, err := s.Entry(id)
	if err != nil {
		return err
	}
	if e.Waiting {
		return nil
	}
	if e.Action != action {
		return ErrNotNow
	}
	return jobs.AddData(s.queue, kind, keyOf(id), struct{}{}, s.work(kind))
}

// resumes tells the queue how an undo or retry comes back after a restart.
func (s *Service) resumes() {
	for _, kind := range []jobs.Kind{runUndo, runRetry} {
		jobs.ResumeData(s.queue, kind, s.work(kind))
	}
}

// work takes back or retries the change the key names.
func (s *Service) work(kind jobs.Kind) jobs.Work[struct{}] {
	return func(key string, _ struct{}) func(context.Context) error {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return func(context.Context) error { return err }
		}
		return s.runOf(kind, id)
	}
}

// runOf has the service of the change's library take it back or try again,
// unless that is done: a job may be repeated after a restart.
func (s *Service) runOf(kind jobs.Kind, id int64) func(context.Context) error {
	return func(context.Context) error {
		c, err := s.log.Get(id)
		if err != nil {
			return err
		}
		service, err := s.libraries.Of(c)
		if err != nil {
			return err
		}
		if kind == runRetry {
			if c.State == model.StateFailed {
				return nil // back to before, as a retry leaves it
			}
			return service.Retry(id)
		}
		if c.State == model.StateUndone {
			return nil
		}
		_, err = service.Undo(id)
		return err
	}
}

func keyOf(id int64) string { return strconv.FormatInt(id, 10) }

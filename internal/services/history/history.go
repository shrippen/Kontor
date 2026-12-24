// Package history shows the changes and takes them back (A-02). A page reads
// only the database; what needs the disk is queued.
//
//	Page ─► entry: state, kind, later change ─► button or reason
//	AskUndo / AskRetry ─► jobs ─► change.Undo / change.Retry
package history

import (
	"context"
	"errors"
	"strconv"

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
	ErrReadOnly = errors.New("changing is off")
	// ErrNotNow means the change is not one this can be done with.
	ErrNotNow = errors.New("not possible with this change")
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
	Album   string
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
}

// New returns the service; log is that of the music.
func New(libraries change.Libraries, log *repos.Changes, queue *jobs.Queue) *Service {
	return &Service{libraries: libraries, log: log, queue: queue}
}

// Page lists a page of changes, newest first, from page 1 on, and says
// whether older ones follow.
func (s *Service) Page(page int) (entries []Entry, more bool, err error) {
	// One more than shown tells whether a next page is there.
	ids, err := s.log.Page(pageSize+1, (page-1)*pageSize)
	if err != nil {
		return nil, false, err
	}
	if more = len(ids) > pageSize; more {
		ids = ids[:pageSize]
	}
	entries, err = s.entries(ids)
	return entries, more, err
}

// Of lists the changes of a folder of the music, newest first.
func (s *Service) Of(folder string) ([]Entry, error) {
	ids, err := s.log.OfFolder(folder)
	if err != nil {
		return nil, err
	}
	return s.entries(ids)
}

func (s *Service) entries(ids []int64) ([]Entry, error) {
	out := make([]Entry, 0, len(ids))
	for _, id := range ids {
		e, err := s.Entry(id)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// Entry returns one change with its steps and what may be done with it.
func (s *Service) Entry(id int64) (Entry, error) {
	c, err := s.log.Get(id)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{Change: c, Album: change.Album(c), View: change.View(c)}
	if e.Album == "" {
		e.Album = c.Title
	}

	action := ActionRetry
	if s.orphaned(c) {
		e.Why = whyLibrary
	} else if c.State != model.StateStuck {
		action = ActionUndo
		if e.Why, e.Other, err = s.refusal(c); err != nil {
			return Entry{}, err
		}
	}

	key := keyOf(id)
	e.Waiting = s.queue.Busy(runUndo, key) || s.queue.Busy(runRetry, key)
	if e.Why != "" {
		return e, nil // over by now: an old failure is of no interest
	}

	for _, kind := range []jobs.Kind{runUndo, runRetry} {
		if failure := s.queue.Err(kind, key); failure != nil {
			e.Failed = failure.Error()
		}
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
func (s *Service) refusal(c model.Change) (Why, int64, error) {
	switch c.State {
	case model.StatePlanned:
		return whyPlanned, 0, nil
	case model.StateRunning, model.StateReverting:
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

	return outdated(log, c)
}

// outdated is refusal for what came later. Where the files alone decide nothing does:
// the page that asks names it.
func outdated(log *repos.Changes, c model.Change) (Why, int64, error) {
	if c.Kind.ByFiles() {
		return "", 0, nil
	}
	later, err := log.Later(c)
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
func (s *Service) AskUndo(id int64) error {
	return s.ask(id, ActionUndo, runUndo, func(service *change.Service) error {
		_, err := service.Undo(id)
		return err
	})
}

// AskRetry queues another try to take a stuck change back.
func (s *Service) AskRetry(id int64) error {
	return s.ask(id, ActionRetry, runRetry, func(service *change.Service) error {
		return service.Retry(id)
	})
}

// ask queues the job for the service of the change's library if the change
// allows the action now. Asked twice, the one that waits does it.
func (s *Service) ask(id int64, action Action, kind jobs.Kind, run func(*change.Service) error) error {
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
	service, err := s.libraries.Of(e.Change)
	if err != nil {
		return err
	}
	return s.queue.Add(jobs.Job{Kind: kind, Key: keyOf(id), Run: func(context.Context) error { return run(service) }})
}

func keyOf(id int64) string { return strconv.FormatInt(id, 10) }

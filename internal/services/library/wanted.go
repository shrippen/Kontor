package library

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"

	"kontor/internal/services/jobs"
)

// Where the albums belong (wanted) holds for the files as they are: a change
// drops the proposals of the albums it touches, and may free or take the folder
// another one wants. So all are worked out anew, without waiting for a scan:
//
//	change ─► Changed ─► job ─┐
//	run    ─► once at its end ┼─► want ─► wanted
//	page   ─► if still behind ┘
const runWanted jobs.Kind = "library.wanted"

// wanting remembers what the proposals hold for.
type wanting struct {
	mu sync.Mutex
	// atEnd is set once a run works the proposals out at its end: its job still
	// counts as running, but a change from then on is followed like any other.
	atEnd atomic.Bool
	// ended is what change.Service.Ended said when they were worked out; 0
	// also before the first change, when the last scan's still hold.
	ended int64
}

// Changed has the proposals worked out anew after a change of the files
// (change.OnApplied). It does not block.
func (s *Service) Changed([]string) {
	queue := s.shown.queue
	if queue == nil || s.running() {
		return
	}
	// One that waits will see this change; one that runs may have read before it.
	if slices.ContainsFunc(queue.List(), func(one jobs.Listed) bool { return one.Kind == runWanted && !one.Running }) {
		return
	}
	job := jobs.Job{Kind: runWanted, Run: func(context.Context) error {
		s.settle()
		return nil
	}}
	if err := queue.Add(job); err != nil {
		slog.Warn("where the albums belong", "err", err) // the next page works it out
	}
}

func (s *Service) running() bool {
	return s.many != nil && !s.wanting.atEnd.Load() && s.many.queue.Busy(askRun, "")
}

// endRun catches up once for all changes of a run.
func (s *Service) endRun() {
	s.wanting.atEnd.Store(true)
	s.catchUp()
}

// settle catches up, but not while a run goes on: that does it once, at its end.
func (s *Service) settle() {
	if !s.running() {
		s.catchUp()
	}
}

// catchUp works the proposals out if a change ended since they were. A failure
// leaves them as they are; the next scan tells.
func (s *Service) catchUp() {
	if s.edits.changes == nil {
		return
	}
	s.wanting.mu.Lock()
	defer s.wanting.mu.Unlock()

	ended, err := s.edits.changes.Ended()
	if err == nil && s.wanting.ended == ended {
		return
	}
	if err == nil {
		err = s.wantAt(ended)
	}
	if err != nil {
		slog.Warn("where the albums belong", "err", err)
	}
}

// wantAnew works the proposals out, as a scan does: the rules may have changed.
func (s *Service) wantAnew() error {
	if s.edits.changes == nil {
		return s.want()
	}
	s.wanting.mu.Lock()
	defer s.wanting.mu.Unlock()

	ended, err := s.edits.changes.Ended()
	if err != nil {
		return err
	}
	return s.wantAt(ended)
}

// wantAt is want for this many changes; the caller holds wanting.mu.
func (s *Service) wantAt(ended int64) error {
	if err := s.want(); err != nil {
		return err
	}
	s.wanting.ended = ended
	return nil
}

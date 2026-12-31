package books

import (
	"context"
	"errors"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// What the owner asked for outlives a restart. Every job looks again before it
// writes, as it does when asked; what a run has done is told by the history.
// An m4b that was half joined was never given its name, so it is joined anew.

// keptStore is what is kept of an import: the preview and what was said yes to.
type keptStore struct {
	ID    int64  `json:"id"`
	Shown string `json:"shown,omitempty"`
}

// keptLane is what is kept of a move to the other lane: where to, and the files
// the book had at the click.
type keptLane struct {
	To   []byte `json:"to"`
	Seen string `json:"seen"`
}

// resumeInbox tells the queues how the requests of the inbox come back.
func (s *Service) resumeInbox() {
	jobs.ResumeData(s.in.Queue, askPreview, s.previewWork)
	jobs.ResumeData(s.in.Queue, askStore, s.storeWork)
	jobs.ResumeData(s.in.Queue, askLane, s.laneWork)
}

func (s *Service) previewWork(folder string, _ struct{}) func(context.Context) error {
	return func(ctx context.Context) error { return s.preview(ctx, folder, model.OriginOwner) }
}

// laneWork moves the book, if the folder still holds the one that was clicked.
func (s *Service) laneWork(folder string, kept keptLane) func(context.Context) error {
	return func(ctx context.Context) error {
		book, err := s.in.Waiting.Get(folder)
		if errors.Is(err, ErrNoBook) {
			return nil
		}
		if err != nil {
			return err
		}
		if Shown(FilesOf(book)) != kept.Seen {
			return ErrChanged
		}
		return s.toLane(ctx, folder, string(kept.To))
	}
}

// storeWork takes in the book by its preview, if that is still the one the
// owner saw. A book that left the list is in.
func (s *Service) storeWork(folder string, kept keptStore) func(context.Context) error {
	return func(context.Context) error {
		found, err := s.Arrival(folder)
		if errors.Is(err, ErrNoBook) {
			return nil
		}
		if err != nil {
			return err
		}
		if found.Change == nil {
			// The repair at the start may have finished an import cut short.
			planned, err := s.shelves[found.Library].Changes.Get(kept.ID)
			if err == nil && planned.State == model.StateApplied {
				return s.entered(found)
			}
			return ErrNoPreview
		}
		if found.Change.ID != kept.ID {
			return ErrNoPlan
		}
		if !heard(found.WaitingBook) {
			return ErrNotNow // the pass reads it again
		}
		if found.Mix != nil && found.Mix.Seen() != kept.Shown {
			return ErrMixed
		}
		return s.takeSaid(found, kept.ID, kept.Shown)
	}
}

package originals

import (
	"context"
	"slices"

	"kontor/internal/services/books"
)

// What the owner asked for outlives a restart, see services/books. A restart
// finds the libraries and backup unread. A run that came back waits for the
// reading, and the scans do not wait for it meanwhile (bookcare.Care.AwaitFix).

// keptRetire is what is kept of the move of one original: the book it became
// and what stood for it at the click (Match.Seen).
type keptRetire struct {
	Book BookAt `json:"book"`
	Seen string `json:"seen"`
}

// retireKept moves one original, asked now.
func (s *Service) retireKept(name string, kept keptRetire) func(context.Context) error {
	return s.retireWork(name, kept.Book)
}

// retireAgain is the move of one original that came back: another original of
// the name is left, as nobody clicked it.
func (s *Service) retireAgain(name string, kept keptRetire) func(context.Context) error {
	return func(ctx context.Context) error {
		if s.backup == nil {
			return books.ErrNoBackup
		}
		if err := s.ReadAgain(ctx); err != nil {
			return err
		}
		matches, err := s.matched()
		if err != nil {
			return err
		}
		if slices.ContainsFunc(matches, func(m Match) bool { return m.Name == name && m.Seen != kept.Seen }) {
			s.backup.refused.Store(refusalOf(name, errDiffers))
			return errDiffers
		}
		return s.retireKept(name, kept)(ctx)
	}
}

// ReadAgain has backup read and waits until all libraries are.
func (s *Service) ReadAgain(ctx context.Context) error {
	defer s.books.Await()()
	if _, err := s.ScanOriginals(ctx); err != nil {
		return err
	}
	_, err := s.awaitRead(ctx)
	return err
}

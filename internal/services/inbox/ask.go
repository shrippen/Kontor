package inbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"kontor/internal/model"
)

// askQueue is how many requests wait for the import that runs.
const askQueue = 16

var (
	// ErrNoFolder means no search of the folder is stored.
	ErrNoFolder = errors.New("no such folder in auto, preview or bootleg")
	// ErrNoRelease means the release is not one the search found.
	ErrNoRelease = errors.New("not a release found for this folder")
	// ErrReadOnly means nothing is stored now: the read-only switch is on.
	ErrReadOnly = errors.New("storing is off")
	// ErrFull means too many requests wait.
	ErrFull = errors.New("too many albums wait to be stored")
)

// ask is the owner's request to store a folder as a release; an empty
// release keeps the tags the album has (bootleg).
type ask struct{ folder, release string }

// Writes says whether albums can be stored now: Watch runs in mode
// AlsoImport.
func (s *Service) Writes() bool { return s.writing.Load() }

// Ask queues the import of a folder in auto, preview or bootleg as one of
// the releases its search found; from bootleg, with no release, as it is
// (E-03). It only queues: Watch imports, one album after the other.
func (s *Service) Ask(folder, release string) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	found, err := s.matches.All()
	if err != nil {
		return err
	}
	f, ok := found[folder]
	if !ok {
		return ErrNoFolder
	}
	if !offers(f, release) {
		return ErrNoRelease
	}

	select {
	case s.asks <- ask{folder, release}:
		return nil
	default:
		return ErrFull
	}
}

// offers says whether a folder may be stored as this release: one of the
// candidates, or none from bootleg, which is never searched.
func offers(f model.Found, release string) bool {
	if isBootleg(f.Folder) {
		return release == ""
	}
	return release != "" && slices.ContainsFunc(f.Candidates, func(c model.Candidate) bool { return c.ReleaseID == release })
}

// serve imports what the owner asked, one album after the other, until
// ctx ends. Failures are handled as in a pass.
func (s *Service) serve(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-s.asks:
			s.take(ctx, a)
		}
	}
}

// take imports one asked album, if its search is still stored and the
// folder still holds what it held then and has been quiet (E-06); else
// the ask is dropped and the page shows the form again.
func (s *Service) take(ctx context.Context, a ask) {
	err := s.takeAsked(ctx, a)
	if err != nil && ctx.Err() == nil {
		slog.Error("store an album", "folder", a.folder, "err", err)
	}
}

func (s *Service) takeAsked(ctx context.Context, a ask) error {
	s.storing.Lock()
	defer s.storing.Unlock()

	found, err := s.matches.All()
	f, ok := found[a.folder]
	if err != nil || !ok {
		return err
	}
	current, err := s.holding(ctx)
	if err != nil {
		return err
	}
	// A search is stored only once its folder was quiet (refresh), so the
	// same files still there mean it has been quiet since.
	if unit, ok := current[f.Folder]; !ok || !same(f, unit) {
		slog.Warn("ask dropped: folder changed or not quiet", "folder", a.folder)
		return nil
	}
	return s.importLocked(ctx, f, a.release)
}

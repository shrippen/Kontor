package change

import (
	"errors"
	"io/fs"

	"kontor/internal/files/apply"
)

// Still is Alone for a run that only reads: it does not try whether files can
// be written, so the library may be mounted read-only. As all libraries share
// one lock, no change of any runs meanwhile.
//
// Without the folder of that lock, the trash of the music, no change runs
// either: its disk is away or nothing was ever changed. One that makes the
// folder meanwhile is not kept out; the next run sees what it did.
func (s *Service) Still(fn func() error) error {
	unlock, err := s.writer.Hold()
	if errors.Is(err, apply.ErrReadOnly) || errors.Is(err, fs.ErrNotExist) {
		return fn()
	}
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

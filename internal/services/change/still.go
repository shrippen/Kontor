package change

import (
	"errors"

	"kontor/internal/files/apply"
)

// Still is Alone for a run that only reads: it does not try whether files can
// be written, so the library may be mounted read-only. As all libraries share
// one lock, no change of any runs meanwhile.
func (s *Service) Still(fn func() error) error {
	unlock, err := s.writer.Hold()
	if errors.Is(err, apply.ErrReadOnly) {
		return fn()
	}
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

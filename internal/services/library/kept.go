package library

import (
	"slices"

	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// Fields the owner protects (T-03): no comparison writes them, nor a
// replacement of the album (services/prepare). By hand they stay editable.

// ErrKept means a preview would write a field that is protected by now.
var ErrKept = change.ErrKept

// Guard says what becomes of a field.
type Guard int

const (
	GuardField Guard = iota // protect it
	FreeField               // let it be written again
)

// Kept returns the protected tags of an album.
func (s *Service) Kept(folder string) ([]string, error) { return s.albums.Kept(folder) }

// SetKept protects a tag of an album, or frees it.
func (s *Service) SetKept(folder, tag string, guard Guard) error {
	if _, err := s.albums.Entry(folder); err != nil {
		return err
	}
	if err := checkName(tag); err != nil {
		return err
	}
	if guard == GuardField {
		return s.albums.Keep(folder, tag)
	}
	return s.free(folder, tag)
}

// free lets a field be written again, under whichever of its names it is stored.
func (s *Service) free(folder, tag string) error {
	kept, err := s.albums.Kept(folder)
	if err != nil {
		return err
	}
	for _, one := range kept {
		if !plan.SameKept(one, tag) {
			continue
		}
		if err := s.albums.Unkeep(folder, one); err != nil {
			return err
		}
	}
	return nil
}

// isKept says whether a tag is protected, in any spelling.
func isKept(kept []string, tag string) bool {
	return slices.ContainsFunc(kept, func(k string) bool { return plan.SameKept(k, tag) })
}

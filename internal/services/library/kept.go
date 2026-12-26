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
	if guard == FreeField {
		return s.albums.Unkeep(folder, tag)
	}
	return s.albums.Keep(folder, tag)
}

// isKept says whether a tag is protected, in any spelling.
func isKept(kept []string, tag string) bool {
	return slices.ContainsFunc(kept, func(k string) bool { return plan.SameTag(k, tag) })
}

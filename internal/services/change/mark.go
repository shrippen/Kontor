package change

import (
	"crypto/rand"
	"errors"
	"fmt"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The mark tells the library from an empty mount point. Only this service
// writes it into the folder.

// identify makes sure this is the library these changes belong to, and marks
// one with music that has no mark yet.
func (s *Service) identify() error {
	found, err := s.writer.Mark()
	if err != nil {
		return err
	}
	is, err := s.marks.Compare(found)
	switch {
	case err != nil:
		return err
	case is == repos.LibraryOther:
		return ErrLibrary
	case is == repos.LibraryKnown:
		return nil
	}

	empty, err := scan.Empty(s.folders, model.RootLibrary)
	if err != nil {
		return err
	}
	if empty {
		return ErrNewLibrary
	}
	return s.mark("")
}

// named says which library an error of identify is about, unless it is the
// music.
func (s *Service) named(err error) error {
	name := s.changes.Library()
	switch {
	case name == model.MusicLibrary:
		return err
	case errors.Is(err, ErrNewLibrary):
		return fmt.Errorf("library %q: %w, here with its name: kontor adopt %q", name, err, name)
	}
	return fmt.Errorf("library %q: %w", name, err)
}

// Adopt makes the folder that is there now the known library: the first
// time if it is empty, or when the mark got lost. A library that had music
// and is empty now is an empty mount point.
func (s *Service) Adopt() error {
	unlock, err := s.writer.Lock()
	if err != nil {
		return err
	}
	defer unlock()

	mark, err := s.writer.Mark()
	if err != nil {
		return err
	}
	if mark != "" {
		return s.marks.Set(mark)
	}

	known, err := s.marks.Get()
	if err != nil {
		return err
	}
	empty, err := scan.Empty(s.folders, model.RootLibrary)
	if err != nil {
		return err
	}
	if known != "" && empty {
		return ErrLibrary
	}
	return s.mark(known)
}

// mark writes the mark, a new one if it is "".
func (s *Service) mark(mark string) error {
	if mark == "" {
		mark = rand.Text()
	}
	if err := s.writer.SetMark(mark); err != nil {
		return err
	}
	return s.marks.Set(mark)
}

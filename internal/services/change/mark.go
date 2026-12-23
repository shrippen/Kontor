package change

import (
	"crypto/rand"
	"fmt"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The mark tells the library from an empty mount point. Only this service
// writes it into the folder.

// identify makes sure this is the library these changes belong to, and marks
// one with music that has no mark yet. A library with a name is known only
// once it was adopted: that makes sure no other has its folder.
func (s *Service) identify() error {
	found, err := s.writer.Mark()
	if err != nil {
		return err
	}
	if name := s.changes.Library(); name != model.MusicLibrary {
		known, err := s.marks.Get()
		if err != nil {
			return err
		}
		if known == "" {
			return s.unnamed()
		}
	}
	is, err := s.marks.Compare(found)
	switch {
	case err != nil:
		return err
	case is == repos.LibraryOther:
		return s.other()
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
	return s.mark(rand.Text())
}

// unnamed is why a library with a name does not write before it was adopted.
func (s *Service) unnamed() error {
	empty, err := scan.Empty(s.folders, model.RootLibrary)
	if err != nil {
		return err
	}
	if empty {
		return fmt.Errorf("%w, and its folder is empty: is it mounted? If an empty one is right, run once: kontor adopt %q", errNoMark, s.changes.Library())
	}
	return fmt.Errorf("%w; if its folder is right, run once: kontor adopt %q", errNoMark, s.changes.Library())
}

// other is why a folder without the known mark is refused, with the way out.
func (s *Service) other() error {
	empty, err := scan.Empty(s.folders, model.RootLibrary)
	if err != nil {
		return err
	}
	name := s.changes.Library()
	if empty || name == model.MusicLibrary {
		return s.unmounted()
	}
	return fmt.Errorf("%w If its folder in kontor.yaml is right, run once: kontor adopt %q", ErrLibrary, name)
}

// unmounted is why an empty folder is not taken for a library that had files.
func (s *Service) unmounted() error {
	if s.changes.Library() == model.MusicLibrary {
		return ErrLibrary
	}
	return fmt.Errorf("%w If this empty folder is meant, give it a name in kontor.yaml that was not used yet", ErrLibrary)
}

// named says which library an error of identify is about, unless it is the
// music.
func (s *Service) named(err error) error {
	if s.changes.Library() == model.MusicLibrary {
		return err
	}
	return fmt.Errorf("library %q: %w", s.changes.Library(), err)
}

// mark writes the mark into the folder and stores it.
func (s *Service) mark(mark string) error {
	if err := s.writer.SetMark(mark); err != nil {
		return err
	}
	return s.marks.Set(mark)
}

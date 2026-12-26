package change

import (
	"fmt"

	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// Present makes sure the library is there and not the empty mount point of its
// disk. It changes nothing. The other libraries ask it of the music before
// they write: their lock is in its trash, and their own often lies beside it.
//
// A trash is no proof: one may have been made in the mount point. Only of a
// library that never got a mark it has to do, if that is empty.
func (s *Service) Present() error {
	found, err := s.writer.Mark()
	if err != nil {
		return err
	}
	is, err := s.marks.Check(found)
	switch {
	case err != nil:
		return err
	case is == repos.LibraryOther:
		return absent(ErrLibrary)
	case is == repos.LibraryKnown:
		return nil
	}

	empty, err := scan.Empty(s.folders, model.RootLibrary)
	if err != nil {
		return absent(err)
	}
	trash, err := files.Exists(s.folders[model.RootTrash])
	if err == nil && empty && !trash {
		err = absent(ErrNewLibrary)
	}
	return err
}

// Require has this library change only while the music is there. It is asked
// before the lock, which makes the trash: that could be in the empty mount
// point of a disk that is away, and the originals of a book would go there.
// Adopting moves no file and does not ask.
func (s *Service) Require(music *Service) { s.music = music }

func (s *Service) needed() error {
	if s.music == nil {
		return nil
	}
	return s.music.Present()
}

func absent(err error) error {
	return fmt.Errorf("no book is stored or taken back while the music is not there: %w", err)
}

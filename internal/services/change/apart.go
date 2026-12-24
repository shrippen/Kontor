package change

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// InBookError is ErrOccupied by another book: the one taken back would lie in it
// or around it.
type InBookError struct {
	Folder string // of the other book
	Later  int64  // the change that put it there and is to be taken back first, or 0
}

func (e *InBookError) Error() string {
	text := fmt.Sprintf("%s: it would share a folder with the book %s", ErrOccupied, e.Folder)
	if e.Later != 0 {
		text += fmt.Sprintf("; take change %d back first", e.Later)
	}
	return text
}
func (e *InBookError) Is(target error) bool { return target == ErrOccupied }

// keepsOut makes sure the undo of a move puts a book into no other and around none:
// one of the two would no longer be a book of its own.
//
//	1: Ann/Box/[P] ─► Ann/P, 2: Ann/x ─► Ann/Box        2 goes back first
//
// Only Undo asks: a repair finishes what was allowed. An album may lie in another.
func (s *Service) keepsOut(change model.Change) error {
	if s.changes.Library() == model.MusicLibrary || !change.Moves() {
		return nil
	}
	name, err := scan.Obstacle(s.folders, inLibrary(change.Replaces))
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrOccupied, name, err)
	}
	if name != "" {
		return fmt.Errorf("%w: %s", ErrOccupied, name)
	}

	other, err := s.neighbour(change)
	if err != nil || other == "" {
		return err
	}
	later, err := s.changes.Arrived(other, change.ID)
	if err != nil {
		return err
	}
	return &InBookError{Folder: other, Later: later}
}

func inLibrary(folder string) model.Place { return model.Place{Root: model.RootLibrary, Rel: folder} }

// neighbour is a book around the folder a move left, or in it, or "". One around
// both folders is none: the moved book lies in it already.
func (s *Service) neighbour(change model.Change) (string, error) {
	for up := path.Dir(change.Replaces); up != "."; up = path.Dir(up) {
		both, err := scan.Within(s.folders, inLibrary(up), inLibrary(change.Folder))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if both {
			break
		}
		book, err := s.bookIn(up, func(folder string) bool { return !scan.IsDisc(path.Base(folder)) })
		if err != nil || book != "" {
			return book, err
		}
	}
	return s.bookIn(change.Replaces, func(folder string) bool { return folder == change.Folder })
}

// bookIn is the first book in a folder, but for the folders skip names, or "".
func (s *Service) bookIn(folder string, skip func(folder string) bool) (string, error) {
	names, _, err := scan.Outside(context.Background(), s.folders, inLibrary(folder), skip)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if book := scan.BookOf(name); book != "" {
			return book, nil
		}
	}
	return "", nil
}

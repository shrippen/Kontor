package books

import (
	"log/slog"
	"path"
	"slices"

	"kontor/internal/model"
)

// Shut are the folders of a library the last scan had no right to look into. What
// the catalogue knew of them stays as it was.
func (s *Service) Shut(library string) (model.Shut, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, err
	}
	return lib.Books.Shut()
}

// keepShut stores them before a scan stores or drops anything.
func (l *shelf) keepShut(shut model.Shut) error {
	if shut != nil {
		slog.Warn("folders of the library cannot be read", "library", l.Name, "folders", shut)
	}
	return l.Books.SetShut(shut)
}

// unseen are the books that stay as they are, as not all of them can be seen, by
// their number, and those that are gone.
func unseen(before, now map[string][]model.File, shut model.Shut) (kept int, gone []string) {
	set := shut.Set()
	for folder := range before {
		if set.Holds(folder) || lacksDisc(folder, shut) {
			kept++
		} else if now[folder] == nil {
			gone = append(gone, folder)
		}
	}
	return kept, gone
}

// lacksDisc says whether a disc of a book is shut: read now, the book would lose it.
func lacksDisc(folder string, shut model.Shut) bool {
	return slices.ContainsFunc(shut, func(at string) bool { return path.Dir(at) == folder && folder != "." && IsDisc(path.Base(at)) })
}

// known is what the catalogue has of all books: their files by folder, and where each
// belongs.
func (l *shelf) known() (cards []model.BookEntry, files map[string][]model.File, rooms []room, err error) {
	if cards, err = l.Books.Cards(); err != nil {
		return nil, nil, nil, err
	}
	if files, err = l.Books.Files(); err != nil {
		return nil, nil, nil, err
	}
	shut, err := l.Books.Shut()
	if err != nil {
		return nil, nil, nil, err
	}
	return cards, files, l.rooms(cards, shut), nil
}

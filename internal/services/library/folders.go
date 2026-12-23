package library

import (
	"errors"
	"slices"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// ErrNoFolder means the last scan found no such folder.
var ErrNoFolder = errors.New("no such folder")

// top is the library itself.
const top = "."

// Tree is one folder of the library as the last scan found it (S-04).
type Tree struct {
	Folder   string // "." for the library
	Album    bool
	Branches []model.Branch
	Files    []model.AlbumFile // that lie in it
	Foreign  map[string]bool   // of them, by name
	Unread   bool              // it holds something hidden or unfinished
}

// Tree shows a folder; "" or "." is the library.
func (s *Service) Tree(folder string) (Tree, error) {
	if folder == "" {
		folder = top
	}
	out := Tree{Folder: folder, Foreign: map[string]bool{}}
	albums, err := s.albums.Folders()
	if err != nil {
		return out, err
	}
	bare, err := s.albums.BareFolders()
	if err != nil {
		return out, err
	}
	foreign, err := s.albums.Foreign()
	if err != nil {
		return out, err
	}
	if out.Files, err = s.albums.FilesIn(folder); err != nil {
		return out, err
	}

	out.Album = slices.Contains(albums, folder)
	out.Branches = checks.Branches(folder, albums, bare, foreign)
	for _, f := range foreign {
		if f.Folder == folder {
			out.Foreign[f.Name] = true
		}
	}
	here, known := bare[folder]
	out.Unread = here.Unread
	if !known && !out.Album && len(out.Branches) == 0 && len(out.Files) == 0 && folder != top {
		return out, ErrNoFolder
	}
	return out, nil
}

// Odd returns the files that do not belong to the music, and the folders
// that hold neither a file nor a folder.
func (s *Service) Odd() (foreign []model.AlbumFile, empty []string, err error) {
	if foreign, err = s.albums.Foreign(); err != nil {
		return nil, nil, err
	}
	bare, err := s.albums.BareFolders()
	if err != nil {
		return nil, nil, err
	}
	albums, err := s.albums.Folders()
	if err != nil {
		return nil, nil, err
	}
	return foreign, checks.Empty(albums, bare, foreign), nil
}

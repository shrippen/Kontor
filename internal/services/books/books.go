// Package books keeps the catalogue of the libraries of audiobooks in step
// with their files, and takes in the books of the inbox. It writes to none of
// these folders itself: a book comes in as a change (services/change).
package books

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
)

var (
	// ErrNoLibrary means kontor.yaml names no such library of audiobooks.
	ErrNoLibrary = model.NotFound("no such library")

	// ErrNoBook means the library has no book in that folder.
	ErrNoBook = repos.ErrNoBook

	// errOther means the folder lacks the mark Kontor gave the library:
	// another disk, or one not mounted, in its place.
	errOther = errors.New("this is not the library Kontor knows: is it mounted?")

	// errEmpty means a library that had books has none now.
	errEmpty = errors.New("no books in the library; is it mounted?")
)

// ChapterReader reads the chapters of an audio file (drivers/ffmpeg).
type ChapterReader interface {
	Chapters(ctx context.Context, file string) ([]model.Chapter, error)
}

// Library is one library of audiobooks, by its name in kontor.yaml.
type Library struct {
	Name    string
	Folders files.Folders
	Books   *repos.Books
	Marks   *repos.Mark

	Paths *paths.Rules // where a book belongs

	// For the inbox only.
	Inbox   string // its folder there, "auto/Audiobooks"
	Changes *change.Service
	Shop    string // the country of Audible to ask, "de"
}

// shelf is a library with how far its scan is.
type shelf struct {
	Library
	progress progress
	scanning sync.Mutex   // one scan at a time
	scans    atomic.Int64 // the scans begun, see settled
	partial  atomic.Bool  // see Partial
	ended    atomic.Int64 // the changes the last scan saw, see unread
	fixing   fixing
	seen     looked
	blocks   atomic.Pointer[[]Block] // see Blocks
	silent   atomic.Pointer[unheard] // by the last look at the folders, see silent
	checked  atomic.Pointer[checked] // whether it can be written
	unseen   atomic.Pointer[string]  // why the last look could not read its folder of the inbox
	broken   sync.Map                // model.File: broken for good, see damaged
}

// Service reads the libraries of audiobooks and takes books in.
type Service struct {
	names    []string // in the order of kontor.yaml
	shelves  map[string]*shelf
	chapters ChapterReader // nil: the program is missing
	in       *inbox        // nil: books are only read
	turn     sync.Mutex    // one request of the owner about a waiting book at a time
	backup   *backup       // nil: kontor.yaml names no folder of originals
}

// New returns the service for these libraries; it touches none of their folders.
func New(libraries []Library) *Service {
	s := &Service{shelves: map[string]*shelf{}}
	for _, library := range libraries {
		s.names = append(s.names, library.Name)
		s.shelves[library.Name] = &shelf{Library: library}
		s.shelves[library.Name].partial.Store(true)
	}
	return s
}

// UseChapters has the chapters of the books read.
func (s *Service) UseChapters(reader ChapterReader) { s.chapters = reader }

// Names are the libraries, in the order of kontor.yaml.
func (s *Service) Names() []string { return s.names }

func (s *Service) shelf(library string) (*shelf, error) {
	if found := s.shelves[library]; found != nil {
		return found, nil
	}
	return nil, ErrNoLibrary
}

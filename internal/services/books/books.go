// Package books keeps the catalogue of the libraries of audiobooks in step
// with their files, and takes in the books of the inbox. It writes to none of
// these folders itself: a book comes in as a change (services/change).
package books

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

var (
	// ErrNoLibrary means kontor.yaml names no such library of audiobooks.
	ErrNoLibrary = model.NotFound("no such library")

	// ErrNoBook means the library has no book in that folder.
	ErrNoBook = repos.ErrNoBook

	// errOther means the folder lacks the mark Kontor gave the library:
	// another disk, or one not mounted, in its place.
	errOther = errors.New("this is not the library Kontor knows: is it mounted?")

	// ErrNoBackup means kontor.yaml names no folder of originals.
	ErrNoBackup = model.NotFound("no folder of originals")

	// errEmpty means a library that had books has none now.
	errEmpty = errors.New("no books in the library; is it mounted?")
)

// EndsRun is a failure that is not of the one thing a run is at: it ends the run.
type EndsRun struct{ Err error }

func (e EndsRun) Error() string { return e.Err.Error() }

// Unwrap returns the failure itself.
func (e EndsRun) Unwrap() error { return e.Err }

// FixPause is how often bookcare.Care.AwaitFix and a run of checks look.
const FixPause = 500 * time.Millisecond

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
	progress Tracker
	scans    atomic.Int64            // the scans begun, see settled
	partial  atomic.Bool             // see Partial
	ended    atomic.Int64            // the changes the last scan saw, see unread
	blocks   atomic.Pointer[[]Block] // see Blocks
	silent   atomic.Pointer[unheard] // by the last look at the folders, see silent
	unseen   atomic.Pointer[string]  // why the last look could not read its folder of the inbox
	broken   sync.Map                // model.File: broken for good, see damaged
}

// Service reads the libraries of audiobooks and takes books in.
type Service struct {
	awaiting atomic.Bool // a job that came back waits for reading, see bookcare.Care.AwaitFix
	names    []string    // in the order of kontor.yaml
	shelves  map[string]*shelf
	onPass   func() (done func()) // nil: nobody asks, see OnPass
	chapters ChapterReader        // nil: the program is missing
	player   files.Converting
	in       *inbox     // nil: books are only read
	turn     sync.Mutex // one request of the owner about a waiting book at a time
	// retiring is asked before an original goes to the trash, see GuardRetire.
	retiring func(model.Change) error
	scanned  ScanHook
}

// New returns the service for these libraries; it touches none of their folders.
func New(libraries []Library) *Service {
	s := &Service{shelves: map[string]*shelf{}, scanned: unheeded}
	for _, library := range libraries {
		s.names = append(s.names, library.Name)
		s.shelves[library.Name] = &shelf{Library: library}
		s.shelves[library.Name].partial.Store(true)
	}
	return s
}

// UseChapters has the chapters of the books read.
func (s *Service) UseChapters(reader ChapterReader) { s.chapters = reader }

// GuardRetire has allow asked before a change moves an original to the trash,
// whoever has it applied; it is services/originals. Without it none goes.
func (s *Service) GuardRetire(allow func(model.Change) error) { s.retiring = allow }

// Names are the libraries, in the order of kontor.yaml.
func (s *Service) Names() []string { return s.names }

func (s *Service) shelf(library string) (*shelf, error) {
	if found := s.shelves[library]; found != nil {
		return found, nil
	}
	return nil, ErrNoLibrary
}

// Place is where the m4b of a book belongs in the library, by its path rules.
func (l Library) Place(book model.Book) (string, error) {
	return l.Paths.Track(plan.BookTags(book), M4B)
}

// Shown stands for what a page showed of a book: files, and what is to become
// of them.
func Shown(files []model.File, will ...string) string {
	sum := sha256.New()
	for _, file := range files {
		fmt.Fprintf(sum, "%q %d %d\n", file.Name, file.Size, file.Changed.UnixNano())
	}
	fmt.Fprintf(sum, "%q", will)
	return hex.EncodeToString(sum.Sum(nil)[:8])
}

// Library is the Library of a name that Names has, as the service uses it.
func (s *Service) Library(name string) *Library { return &s.shelves[name].Library }

// OnScan has hook told of the scans, see ScanHook.
func (s *Service) OnScan(hook ScanHook) { s.scanned = hook }

// Queues are those of Inbox for what is put right and for the looks; nil while
// books are only read.
func (s *Service) Queues() (fixes, looks *jobs.Queue) {
	if s.in == nil {
		return nil, nil
	}
	return s.in.Fixes, s.in.Looks
}

// HoldTurn lets one request of the owner through at a time, see turn; call what
// it returns once done.
func (s *Service) HoldTurn() (release func()) {
	s.turn.Lock()
	return s.turn.Unlock
}

// Await notes that a job that came back waits for the libraries to be read, so
// that no scan waits for its run meanwhile; call what it returns once done.
func (s *Service) Await() (done func()) {
	s.awaiting.Store(true)
	return func() { s.awaiting.Store(false) }
}

// Awaiting says whether such a job waits, see Await.
func (s *Service) Awaiting() bool { return s.awaiting.Load() }

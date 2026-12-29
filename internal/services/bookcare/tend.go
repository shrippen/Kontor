package bookcare

import (
	"sync"
	"sync/atomic"

	"kontor/internal/services/books"
	"kontor/internal/services/originals"
)

// Care keeps the shelves in order: it says what the books there need, moves them,
// saves their texts and takes that back. It uses books.Service, which knows nothing
// of it but the hook for scans:
//
//	Care ─► books.Service: Names, Partial, Blocks, Library, Queues, HoldTurn, …
//	Care ─► originals.Service: the runs over originals
//	Care ◄─ books.Service: ScanHook
type Care struct {
	books  *books.Service
	backup *originals.Service // the originals, which runs move to the trash
	tended map[string]*tended
	// originals is the run over originals, which spans the libraries.
	originals fixing
	// The highest number given to a run, and to one over originals: a run that
	// waits has stored none yet. Under books.Service.HoldTurn.
	given, givenOriginals int64
}

// tended is a library with what Care keeps of it.
type tended struct {
	*books.Library
	partial func() bool // see books.Service.Partial
	fixing  fixing
	begun   atomic.Bool // a run of putting right is at work, see AwaitFix
	scanned atomic.Bool // a scan has ended since the start
	seen    looked
	edits   sync.Map // folder → asked, see Editing
}

// New returns the care for the libraries of shelves. It has to be there before
// their first scan.
func New(shelves *books.Service, backup *originals.Service) *Care {
	s := &Care{books: shelves, backup: backup, tended: map[string]*tended{}}
	for _, name := range shelves.Names() {
		s.tended[name] = &tended{Library: shelves.Library(name), partial: func() bool { return shelves.Partial(name) }}
	}
	shelves.OnScan(s.scanning)
	s.resume()
	return s
}

func (s *Care) shelf(library string) (*tended, error) {
	if found := s.tended[library]; found != nil {
		return found, nil
	}
	return nil, books.ErrNoLibrary
}

// scanning is the books.ScanHook: a scan that is over has seen what the runs before it
// did, and one that went well is followed by a look.
func (s *Care) scanning(library string) func(error) {
	lib := s.tended[library]
	known := lib.fixing.changed()
	return func(err error) {
		lib.fixing.read(known)
		lib.scanned.Store(true)
		if err == nil {
			s.lookAfter(lib)
		}
	}
}

// serving says whether changes to the shelves are made at all.
func (s *Care) serving() bool {
	fixes, _ := s.books.Queues()
	return fixes != nil && fixes.Serving()
}

// busy says whether a run of the library waits or goes on.
func (s *Care) busy(library string) bool {
	fixes, _ := s.books.Queues()
	return fixes != nil && fixes.Busy(askFix, library)
}

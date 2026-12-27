package books

import "sync/atomic"

// Care keeps the shelves in order: it says what the books there need, moves them,
// saves their texts and takes that back. It uses Service, which knows nothing of
// it but the hook for scans:
//
//	Care ─► Service: Names, Partial, Blocks, library, queues, holdTurn
//	Care ◄─ Service: scanHook
type Care struct {
	books  *Service
	tended map[string]*tended
	// originals is the run over originals, which spans the libraries.
	originals fixing
	// The highest number given to a run, and to one over originals: a run that
	// waits has stored none yet. Under Service.turn.
	given, givenOriginals int64
}

// tended is a library with what Care keeps of it.
type tended struct {
	*Library
	partial func() bool // see Service.Partial
	fixing  fixing
	begun   atomic.Bool // a run of putting right is at work, see AwaitFix
	scanned atomic.Bool // a scan has ended since the start
	seen    looked
}

// NewCare returns the care for the libraries of books. It has to be there before
// their first scan.
func NewCare(books *Service) *Care {
	s := &Care{books: books, tended: map[string]*tended{}}
	for _, name := range books.Names() {
		s.tended[name] = &tended{Library: books.library(name), partial: func() bool { return books.Partial(name) }}
	}
	books.onScan(s.scanning)
	s.resume()
	return s
}

func (s *Care) shelf(library string) (*tended, error) {
	if found := s.tended[library]; found != nil {
		return found, nil
	}
	return nil, ErrNoLibrary
}

// scanning is the scanHook: a scan that is over has seen what the runs before it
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
	fixes, _ := s.books.queues()
	return fixes != nil && fixes.Serving()
}

// busy says whether a run of the library waits or goes on.
func (s *Care) busy(library string) bool {
	fixes, _ := s.books.queues()
	return fixes != nil && fixes.Busy(askFix, library)
}

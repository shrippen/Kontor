package books

import (
	"cmp"

	"kontor/internal/model"
)

// Failing are the waiting books Kontor tried to take in, in vain, and those that wait with
// them. Whether the cause is one of all books nobody can tell, so the pages give the number.
type Failing struct {
	Count  int
	Flaw   string // why, of the first; "" if that could not be kept
	Others bool   // not all give the same reason
}

// Failing counts the books of a library that say they do not work now, but for those of
// the owner. All of it is stored, so a restart changes nothing.
func (s *Service) Failing(library string) (Failing, error) {
	lib, err := s.shelf(library)
	if err != nil || s.in == nil {
		return Failing{}, err
	}
	labelled, err := s.in.Waiting.Labelled(library, model.HeldRetry, model.HeldNext)
	if err != nil {
		return Failing{}, err
	}
	flaws := map[string]string{} // by folder
	var folders []string
	for _, book := range labelled {
		flaw, fails := s.failing(book)
		if !fails {
			continue
		}
		owned, err := round{s: s}.owned(book)
		if err != nil {
			return Failing{}, err
		}
		if !owned {
			flaws[book.Folder] = flaw
			folders = append(folders, book.Folder)
		}
	}
	if len(folders) == 0 {
		return Failing{}, nil
	}

	// A change that is stuck has words of its own.
	states, err := lib.Changes.TriedStates(folders)
	if err != nil {
		return Failing{}, err
	}
	var out Failing
	for _, folder := range folders {
		if states[folder].Open() {
			continue
		}
		if out.Count++; out.Count == 1 {
			out.Flaw = flaws[folder]
		}
		out.Others = out.Others || flaws[folder] != out.Flaw
	}
	return out, nil
}

// failing says whether a book says so. One whose turn it is does not, but if it failed
// before nothing is known to be better until that try ends.
func (s *Service) failing(book model.WaitingBook) (flaw string, fails bool) {
	auto := noted(book)
	if auto.Held == model.HeldNext {
		return auto.Try.Flaw, s.in.Queue.Serving() && auto.Try.End == model.HeldRetry && auto.Try.Flaw != ""
	}
	return cmp.Or(auto.Flaw, auto.Try.Flaw), true
}

package books

import (
	"errors"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// Failing are the waiting books Kontor tried to take in, in vain, and those that wait with
// them. Whether the cause is one of all books nobody can tell, so the pages give the number.
type Failing struct {
	Count int
	Flaw  string // why, of the first that has a reason; "" if none could be kept
}

// goesOn are the labels of a book Kontor goes on with by itself. If it failed before,
// nothing is known to be better until it got in: it still counts.
//
//	retry ─► next ─► joined, written ─┬─► in
//	  ▲                               └─► turned around ─► retry
//
// HeldTried is among them only for a change that is not over, see Failing.
var goesOn = []model.BookHeld{model.HeldNext, model.HeldMoving, model.HeldScan, model.HeldTried,
	model.HeldAsk, model.HeldAway, model.HeldBusy, model.HeldAnswer}

// Failing counts the books of a library that do not work now, but for those of the owner.
// All of it is stored, so a restart changes nothing.
func (s *Service) Failing(library string) (Failing, error) {
	lib, err := s.shelf(library)
	if err != nil || s.in == nil {
		return Failing{}, err
	}
	labelled, err := s.in.Waiting.Labelled(library, append([]model.BookHeld{model.HeldRetry}, goesOn...)...)
	if err != nil {
		return Failing{}, err
	}
	var found []model.WaitingBook
	var folders []string
	for _, book := range labelled {
		fails, err := s.failing(book)
		if err != nil {
			return Failing{}, err
		}
		if fails {
			found, folders = append(found, book), append(folders, book.Folder)
		}
	}
	if len(found) == 0 {
		return Failing{}, nil
	}

	states, err := lib.Changes.TriedStates(folders)
	if err != nil {
		return Failing{}, err
	}
	var out Failing
	for _, book := range found {
		state, held := states[book.Folder], noted(book).Held
		if state == model.StateStuck || held == model.HeldTried && !state.Open() {
			continue // it waits for the owner, and has words of its own
		}
		out.Count++
		if out.Flaw == "" {
			out.Flaw = flawOf(book)
		}
	}
	return out, nil
}

// failing says whether a labelled book failed, with the files it has, and is not the
// owner's.
func (s *Service) failing(book model.WaitingBook) (bool, error) {
	if auto := noted(book); auto.Held != model.HeldRetry {
		if auto.Try.End != model.HeldRetry || auto.Try.Flaw == "" {
			return false, nil
		}
		whole, err := s.in.Waiting.Get(book.Folder)
		if errors.Is(err, repos.ErrNoBook) {
			return false, nil
		}
		if err != nil || failsOf(whole) == 0 {
			return false, err
		}
	}
	owned, err := round{s: s}.owned(book)
	return !owned, err
}

// flawOf is why a book failed. With a label of its own for that, an older reason would be
// a wrong one.
func flawOf(book model.WaitingBook) string {
	if auto := noted(book); auto.Held != model.HeldRetry {
		return auto.Try.Flaw
	}
	return noted(book).Flaw
}

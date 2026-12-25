package books

import (
	"slices"

	"kontor/internal/model"
)

// Halt is a reason for which no book of the inbox is taken in by itself.
type Halt struct {
	Why  model.BookHeld
	Flaw string // more of that, or ""
}

// halts is what of the libraries holds every book of the inbox, the first reason
// first. held and the pages ask here, so such a reason belongs nowhere else.
func (r round) halts() (out []Halt) {
	if r.shut != "" {
		out = append(out, Halt{model.HeldLibrary, r.shut})
	}
	if r.unread != "" {
		out = append(out, Halt{model.HeldScan, r.unread})
	}
	if r.old != "" {
		out = append(out, Halt{model.HeldScan, r.old})
	}
	if len(r.blocks) > 0 {
		out = append(out, Halt{r.blocks[0].Why, r.blocks[0].String()})
	}
	return out
}

// Halts says why nothing is taken in by itself because of a library, as far as it
// does not pass by itself: a scan that runs or is still to come does. It asks what
// is known already and waits for no folder and nobody.
func (s *Service) Halts(library string) ([]Halt, error) {
	lib, err := s.shelf(library)
	if err != nil {
		return nil, err
	}
	r := round{s: s}
	if err := r.state(lib); err != nil {
		return nil, err
	}
	if found := lib.blocks.Load(); found != nil {
		r.blocks = *found
	}
	scan, err := s.Progress(library)
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(r.halts(), func(h Halt) bool { return h.Why == model.HeldScan && (scan.Running || scan.Err == "") })

	// What could not be written or stored stops all as well.
	if last := lib.checked.Load(); last.state() == UnreadyRefused {
		return append(out, Halt{model.HeldRetry, last.why}), nil
	}
	stop, err := s.stopIn(library)
	if err != nil || stop.Stop.IsZero() {
		return out, err
	}
	return append(out, Halt{model.HeldRetry, stop.Flaw}), nil
}

// stopIn is the failure of a book of the library that stops all books now, as
// sifted has it, or none. One that could not be stored is in memory only.
func (s *Service) stopIn(library string) (model.BookTry, error) {
	if s.in == nil {
		return model.BookTry{}, nil
	}
	waiting, err := s.in.Waiting.All()
	if err != nil {
		return model.BookTry{}, err
	}
	stop := stopOf(slices.DeleteFunc(waiting, func(b model.WaitingBook) bool { return b.Library != library }))
	if last := s.in.unkept.Load(); last != nil && last.library == library && last.stop.Stop.After(stop.Stop) {
		stop = last.stop
	}
	if !s.in.now().Before(stop.Stop) {
		return model.BookTry{}, nil
	}
	return stop, nil
}

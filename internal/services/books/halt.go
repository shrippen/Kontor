package books

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/repos"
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

	// What could not be written, stored or read stops all as well. The first is what the
	// books say, and one is enough: they mostly come of the same.
	flaw, stops, err := s.stoppedIn(library)
	switch last, unseen := lib.checked.Load(), lib.unseen.Load(); {
	case err != nil:
		return nil, err
	case stops:
		out = append(out, Halt{model.HeldRetry, flaw})
	case last.state() == UnreadyRefused:
		out = append(out, Halt{model.HeldRetry, last.why})
	case unseen != nil:
		out = append(out, Halt{model.HeldRetry, *unseen})
	}
	return out, nil
}

// stopped are the books a round left waiting for the failure that stops all, as it
// labelled them. Every round finds them anew.
type stopped struct {
	flaw  string
	books []model.WaitingBook
}

// count adds a book if the pause of that failure is what it waits for.
func (f *stopped) count(r round, book model.WaitingBook, held model.BookHeld) {
	if held == model.HeldRetry && r.now.Before(r.stop.Stop) {
		f.books = append(f.books, model.WaitingBook{Library: book.Library, BookEntry: model.BookEntry{Folder: book.Folder}})
	}
}

// keepStopped keeps what a round found for the pages. If it broke off before it found
// any, the one before it knows better.
func (s *Service) keepStopped(found stopped, err error) {
	if err == nil || len(found.books) > 0 {
		s.in.halted.Store(&found)
	}
}

// stoppedIn says what stops all books, if one of the library waits for it. One the owner
// took over since the last round, or that left, waits no more. While read-only there are
// no rounds: that nothing is taken in is as the owner set it.
func (s *Service) stoppedIn(library string) (flaw string, stops bool, err error) {
	if s.in == nil {
		return "", false, nil
	}
	last := s.in.halted.Load()
	if last == nil {
		return "", false, nil
	}
	for _, one := range last.books {
		if one.Library != library {
			continue
		}
		book, err := s.in.Waiting.Get(one.Folder)
		if errors.Is(err, repos.ErrNoBook) {
			continue
		}
		if err != nil {
			return "", false, err
		}
		if owned, err := (round{s: s}).owned(book); err != nil || !owned {
			return last.flaw, err == nil, err
		}
	}
	return "", false, nil
}

// keepUnseen keeps for Halts whose folder of the inbox a look could not read: each, if
// err says that all of it is shut.
func (s *Service) keepUnseen(ctx context.Context, units map[string]unit, err error) {
	if ctx.Err() != nil {
		return
	}
	for _, name := range s.names {
		lib := s.shelves[name]
		var why *string
		if err != nil {
			why = unseenIn(model.LaneAuto, err)
		}
		for folder, one := range units {
			if one.err != nil && strings.EqualFold(folder, lib.Inbox) {
				why = unseenIn(folder, one.err)
			}
		}
		lib.unseen.Store(why)
	}
}

func unseenIn(folder string, err error) *string {
	out := fmt.Errorf("%w: %s: %w", errInbox, folder, err).Error()
	return &out
}

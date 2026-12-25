package books

import (
	"context"
	"fmt"
	"slices"
	"strings"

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
// is known already and waits for no folder and nobody. What became of a try is not
// among it, see Failing.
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

	switch last, unseen := lib.checked.Load(), lib.unseen.Load(); {
	case last.state() == UnreadyRefused:
		out = append(out, Halt{model.HeldRetry, last.why})
	case unseen != nil:
		out = append(out, Halt{model.HeldRetry, *unseen})
	}
	return out, nil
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

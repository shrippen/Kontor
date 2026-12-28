package library

import (
	"sync"

	"kontor/internal/model"
)

// proposed keeps the proposals until something is written: the page of the
// maintenance and the number beside it in the menu ask for the same ones.
type proposed struct {
	beat func() (int64, error) // nil: nothing is kept

	mu    sync.Mutex
	known bool
	at    int64
	list  []model.Hint
}

// hintsEach is a guess at how many proposals an album has; more only cost time.
const hintsEach = 5

// UseBeat has the proposals kept; beat is another number after each write to
// the database. Call it before the pages are served.
func (s *Service) UseBeat(beat func() (int64, error)) { s.proposed.beat = beat }

// Hints proposes the maintenance each album needs (L-09), from the
// catalogue, and the folders without music the last scan found. The list is
// shared: who reads it must not change it.
func (s *Service) Hints() ([]model.Hint, error) {
	s.settle()
	if s.proposed.beat == nil {
		return s.hints()
	}
	s.proposed.mu.Lock()
	defer s.proposed.mu.Unlock()

	// Asked before the reading: what is written meanwhile makes it old.
	at, err := s.proposed.beat()
	if err != nil {
		return nil, err
	}
	if !s.proposed.known || s.proposed.at != at {
		list, err := s.hints()
		if err != nil {
			return nil, err
		}
		s.proposed.known, s.proposed.at, s.proposed.list = true, at, list
	}
	return s.proposed.list, nil
}

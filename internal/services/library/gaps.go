package library

import (
	"maps"
	"slices"

	"kontor/internal/model"
)

// Gaps says what of the music is not known, by the last scan and the one that
// runs. No folder is touched.
func (s *Service) Gaps() (model.Gaps, error) {
	// First, so a scan that ends meanwhile does not vouch for older rows.
	s.progress.mu.Lock()
	partial := !s.progress.whole
	s.progress.mu.Unlock()

	shut, err := s.albums.Shut()
	if err != nil {
		return model.Gaps{}, err
	}
	unread, err := s.again() // what the next scan reads again
	if err != nil {
		return model.Gaps{}, err
	}
	return model.Gaps{Partial: partial, Shut: shut.Told(), Unread: slices.Sorted(maps.Keys(unread))}, nil
}

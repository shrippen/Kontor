package inbox

import (
	"time"

	"kontor/internal/repos"
)

// UseGenres has every import ask for the genres of tracks without one
// (E-17). Call it before the first preview.
func (s *Service) UseGenres(genres Genres) { s.genres = genres }

// UseMeter has every import measure its tracks (E-17). Call it before
// the first preview.
func (s *Service) UseMeter(meter Meter) { s.meter = meter }

// UseTempo has every import find the tempo of tracks without one (E-17).
// Call it before the first preview, as UseKeys.
func (s *Service) UseTempo(tempo Tempo) { s.tempo = tempo }

// UseKeys has every import find the key of tracks without one (E-17).
func (s *Service) UseKeys(keys Keys) { s.keys = keys }

// UseFingerprint has a search ask by the sound of the files when their tags
// lead to no sure release (E-16). Call it before the first search.
func (s *Service) UseFingerprint(printer Printer, finder Finder) {
	s.prints = &prints{printer: printer, finder: finder, slots: make(chan struct{}, printedAtOnce)}
}

// Remember keeps what MusicBrainz, LRCLIB, Last.fm and AcoustID answer in store
// (A-14): an answer for found, "nothing there" for missed. Call it before use.
func (s *Service) Remember(store *repos.Answers, found, missed time.Duration) {
	s.memory = memory{store: store, found: found, missed: missed}
}

// Forget deletes the answers that expired.
func (s *Service) Forget() error {
	if s.memory.store == nil {
		return nil
	}
	return s.memory.store.Expire(s.memory.since(time.Now()))
}

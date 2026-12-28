package prepare

import (
	"time"

	"kontor/internal/repos"
)

// UseGenres has every import ask for the genres of tracks without one
// (E-17). Call it before the first preview.
func (p *Planner) UseGenres(genres Genres) { p.genres = genres }

// UseArchive has an import without a cover ask the archive for one (#265).
// Call it before the first preview.
func (p *Planner) UseArchive(archive Archive, unusable error) {
	p.archive, p.unusable, p.now = archive, unusable, time.Now
}

// UseMeter has every import measure its tracks (E-17). Call it before
// the first preview.
func (p *Planner) UseMeter(meter Meter) { p.meter = meter }

// UseTempo has every import find the tempo of tracks without one (E-17).
// Call it before the first preview, as UseKeys.
func (p *Planner) UseTempo(tempo Tempo) { p.tempo = tempo }

// UseKeys has every import find the key of tracks without one (E-17).
func (p *Planner) UseKeys(keys Keys) { p.keys = keys }

// UseFingerprint has a search ask by the sound of the files when their tags
// lead to no sure release (E-16). Call it before the first search.
func (p *Planner) UseFingerprint(printer Printer, finder Finder) {
	p.prints = &prints{printer: printer, finder: finder, slots: make(chan struct{}, printedAtOnce)}
}

// Remember keeps what MusicBrainz, LRCLIB, Last.fm, AcoustID and the Cover Art
// Archive (only "nothing there") answer in store
// (A-14): an answer for found, "nothing there" for missed. Call it before use.
func (p *Planner) Remember(store *repos.Answers, found, missed time.Duration) {
	p.memory = memory{store: store, found: found, missed: missed}
}

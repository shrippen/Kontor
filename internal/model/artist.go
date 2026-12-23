package model

// Artist is one answer of a search for an artist to watch (B-01).
type Artist struct {
	ID      string
	Name    string
	Comment string // tells namesakes apart, e.g. "UK rock band"
	Country string // e.g. GB
	Score   int    // how well the name matches, 0 to 100
}

// ReleaseGroup is one work of an artist, whatever its editions (L-06).
type ReleaseGroup struct {
	ID        string
	Title     string
	Type      string   // e.g. Album
	Secondary []string // e.g. Compilation, Live
	FirstDate string   // as known: 2026, 2026-12 or 2026-12-23
	Comment   string
}

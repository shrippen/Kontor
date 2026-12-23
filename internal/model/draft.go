package model

import "time"

// Draft is what an entry of an album at MusicBrainz would say (H-01).
type Draft struct {
	Title, Artist string
	Comment       string   // tells it from other releases of this name
	Kind          string   // e.g. Album
	Secondary     []string // e.g. Live
	Date          string   // as known: 2026, 2026-12 or 2026-12-23
	Country       string   // e.g. DE; XW is worldwide
	Barcode       string   // digits, or NoBarcode
	Label         string
	CatalogNumber string
	Discs         []DraftDisc
	Pictures      []string // the files that may be its cover, below the folder
}

// NoBarcode says that a release is known to have none.
const NoBarcode = "none"

// DraftDisc is one medium.
type DraftDisc struct {
	Format string // as MusicBrainz names it, e.g. CD
	Title  string
	Tracks []DraftTrack
}

// DraftTrack is a track of a medium.
type DraftTrack struct {
	Number, Title, Artist string
	Length                time.Duration
}

// StoredDraft is a draft with what MusicBrainz knows of its album.
type StoredDraft struct {
	Draft
	Read    time.Time
	Files   int   // how many the folder held then
	Bytes   int64 // and their size
	Known   []Candidate
	Checked time.Time // zero: not for the draft as it is
}

// SeedField is a field of a form that is opened filled in.
type SeedField struct{ Name, Value string }

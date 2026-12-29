package model

import "strings"

// SeriesKey is what the volumes of one series share, however its name is
// typed: "Möwe " and "möwe" are one.
func SeriesKey(name string) string { return AnyCaseForm(strings.TrimSpace(name)) }

// ShopBook is what Audible says of a book of the shelf: its language and the
// series it is in.
type ShopBook struct {
	ASIN     string
	Language string
	Series   []ShopSeries
}

// ShopSeries is a series at Audible and the place of one book in it.
type ShopSeries struct {
	ASIN, Name, Part string
}

// ShopVolume is one edition of a book of a series at Audible.
type ShopVolume struct {
	ASIN     string
	Title    string
	Part     string `json:",omitempty"` // "1", "2.5", "1-3" or ""
	Language string `json:",omitempty"` // "german"
	Date     string `json:",omitempty"` // "2027-03-14"; "": not known
	Abridged bool   `json:",omitempty"`
	URL      string // its page
}

// SeriesAnswer is what Audible said of a series of the shelf.
type SeriesAnswer struct {
	Languages []string // of the books of the shelf, as Audible names them
	Volumes   []ShopVolume
}

// SeriesState is what a library has of a series and what it lacks, one edition
// per number.
type SeriesState struct {
	Have, All       int // numbered volumes that are out, or on the shelf
	Missing, Coming []ShopVolume
	// Listed apart, never as missing.
	Bundles, Unnumbered []ShopVolume
}

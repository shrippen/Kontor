package settings

import (
	"fmt"
	"slices"
	"strings"
)

// PreferRelease says which of several editions that match a folder equally
// well is taken:
//
//	prefer_release:
//	  status: [Official]
//	  country: [DE, XW]        # first one first; others after all of these
//	  format: [CD]             # also "Enhanced CD" or "SHM-CD"
//	  date: earliest
type PreferRelease struct {
	Status  []string    `yaml:"status,flow"`
	Country []string    `yaml:"country,flow"`
	Format  []string    `yaml:"format,flow"`
	Date    ReleaseDate `yaml:"date"`
}

// ReleaseDate says whether an older or a newer edition is preferred.
type ReleaseDate string

const (
	DateEarliest ReleaseDate = "earliest"
	DateLatest   ReleaseDate = "latest"
)

var (
	// releaseStates are those MusicBrainz knows.
	releaseStates = []string{"Official", "Promotion", "Bootleg", "Pseudo-Release", "Withdrawn", "Cancelled"}
	// releaseFormats are the families of MusicBrainz' formats: "Vinyl" takes
	// `12" Vinyl` too.
	releaseFormats = []string{"CD", "SACD", "Digital Media", "Vinyl", "Cassette", "DVD", "Blu-ray"}
	// releaseAreas are MusicBrainz' countries that are none: the world,
	// Europe and unknown.
	releaseAreas = []string{"XW", "XE", "XU"}
)

// defaultPreferRelease is what counts where kontor.yaml says nothing.
func defaultPreferRelease() PreferRelease {
	return PreferRelease{Status: []string{"Official"}, Date: DateEarliest}
}

func (p PreferRelease) check() error {
	if unknown, found := unlisted(p.Status, releaseStates); found {
		return fault(faultStatus, fmt.Errorf("prefer_release: status: one of %s, got %q", strings.Join(releaseStates, ", "), unknown), "prefer_release.status")
	}
	if unknown, found := unlisted(p.Format, releaseFormats); found {
		return fault(faultFormat, fmt.Errorf("prefer_release: format: one of %s, got %q", strings.Join(releaseFormats, ", "), unknown), "prefer_release.format")
	}
	for _, code := range p.Country {
		upper := strings.ToUpper(code)
		if !isCountry(upper) && !slices.Contains(releaseAreas, upper) {
			return fault(faultCountry, fmt.Errorf("prefer_release: country: %q is no two-letter country code such as DE or XW", code), "prefer_release.country")
		}
	}
	if p.Date != DateEarliest && p.Date != DateLatest {
		return fault(faultDate, fmt.Errorf("prefer_release: date: %s or %s, got %q", DateEarliest, DateLatest, p.Date), "prefer_release.date")
	}
	return nil
}

// unlisted is the first of values that known lacks, whatever its case.
func unlisted(values, known []string) (string, bool) {
	for _, value := range values {
		if !slices.ContainsFunc(known, func(k string) bool { return strings.EqualFold(k, value) }) {
			return value, true
		}
	}
	return "", false
}

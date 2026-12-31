package library

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// ErrNoAlbum means the catalogue has no album in that folder.
var ErrNoAlbum = repos.ErrNoAlbum

// Cards returns every album as lists show it.
func (s *Service) Cards() ([]model.Card, error) {
	cards, err := s.albums.Cards()
	for i := range cards {
		cards[i].Quality = checks.Quality(cards[i])
		cards[i].Words = checks.Words(cards[i])
	}
	return cards, err
}

// Thumb returns the small cover of an album; empty if there is none.
func (s *Service) Thumb(folder string) ([]byte, error) { return s.albums.Thumb(folder) }

// Faces returns how lists show the albums in these folders, by folder.
func (s *Service) Faces(folders []string) (map[string]model.Face, error) {
	return s.albums.Faces(folders)
}

// Album returns an album with its tracks, their tags and its other files.
func (s *Service) Album(folder string) (model.Entry, error) { return s.albums.Entry(folder) }

// Order is how a list of albums is sorted.
type Order string

const (
	ByAdded  Order = "added"  // newest first
	ByYear   Order = "year"   // oldest first
	byArtist Order = "artist" // then year
)

// Query picks albums out of a list. Empty fields pick all.
type Query struct {
	Text    string // in artist or title, any case
	Decade  int    // 1990 for the nineties; 0 all, NoYear for albums without one
	Quality model.Quality
	Words   model.Words
	Genre   string // any case
	Order   Order
}

// NoYear stands for albums whose tags give no year.
const NoYear = -1

// Find returns the cards that fit q, in its order.
func Find(cards []model.Card, q Query) []model.Card {
	text := strings.ToLower(q.Text)
	found := make([]keyed, 0, len(cards))
	for _, c := range cards {
		if fits(c, q, text) {
			found = append(found, keyed{Card: c, artist: strings.ToLower(c.Artist), title: strings.ToLower(c.Title)})
		}
	}

	switch q.Order {
	case ByYear:
		slices.SortFunc(found, func(a, b keyed) int { return cmp.Or(cmp.Compare(a.Year, b.Year), byName(a, b)) })
	case byArtist:
		slices.SortFunc(found, byName)
	default:
		slices.SortFunc(found, func(a, b keyed) int { return cmp.Or(b.Added.Compare(a.Added), byName(a, b)) })
	}

	out := make([]model.Card, len(found))
	for i, k := range found {
		out[i] = k.Card
	}
	return out
}

// keyed holds a card with its names in lower case, made once for sorting.
type keyed struct {
	model.Card
	artist, title string
}

func fits(c model.Card, q Query, text string) bool {
	return fitsDecade(c, q) && fitsQuality(c, q) && fitsWords(c, q) && fitsGenre(c, q) && named(c, text)
}

func fitsDecade(c model.Card, q Query) bool {
	switch {
	case q.Decade == NoYear:
		return c.Year == 0
	case q.Decade > 0:
		return Decade(c.Year) == q.Decade
	}
	return true
}

func fitsQuality(c model.Card, q Query) bool { return q.Quality == "" || c.Quality == q.Quality }

func fitsWords(c model.Card, q Query) bool { return q.Words == "" || c.Words == q.Words }

func fitsGenre(c model.Card, q Query) bool {
	return q.Genre == "" || slices.ContainsFunc(Genres(c.Genre), func(name string) bool { return strings.EqualFold(name, q.Genre) })
}

// named says whether artist or title hold the text, which is in lower case.
func named(c model.Card, text string) bool {
	return text == "" || strings.Contains(strings.ToLower(c.Artist+" "+c.Title), text)
}

// FilterCounts is how many albums each value of a filter would show.
type FilterCounts struct {
	Decades   map[int]int // every decade of the cards, also with 0
	Qualities map[model.Quality]int
	Words     map[model.Words]int
	Genres    []Tally // most first, each under its most frequent spelling
}

// Count counts for each filter the cards that fit q but for that filter's own
// value: what a click on a value shows.
func Count(cards []model.Card, q Query) FilterCounts {
	out := FilterCounts{Decades: map[int]int{}, Qualities: map[model.Quality]int{}, Words: map[model.Words]int{}}
	genres := map[string]int{}
	text := strings.ToLower(q.Text)
	for _, c := range cards {
		decade, quality, words := fitsDecade(c, q), fitsQuality(c, q), fitsWords(c, q)
		found := named(c, text)
		if found && decade && quality && words {
			countGenres(genres, c.Genre)
		}
		hit := found && fitsGenre(c, q)

		out.Decades[Decade(c.Year)] += one(hit && quality && words)
		if hit && decade && words {
			out.Qualities[c.Quality]++
		}
		if hit && decade && quality {
			out.Words[c.Words]++
		}
	}
	out.Genres = ranked(oneSpelling(genres))
	return out
}

func one(yes bool) int {
	if yes {
		return 1
	}
	return 0
}

func byName(a, b keyed) int {
	return cmp.Or(cmp.Compare(a.artist, b.artist), cmp.Compare(a.Year, b.Year), cmp.Compare(a.title, b.title), cmp.Compare(a.Folder, b.Folder))
}

// Decade is the decade of a year (1994 → 1990); NoYear for 0.
func Decade(year int) int {
	if year == 0 {
		return NoYear
	}
	return year / 10 * 10
}

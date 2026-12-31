package library

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"kontor/internal/model"
)

const (
	growthMonths = 24
	monthName    = "2006-01"
	// genreSep joins the genres of an album in the catalogue.
	genreSep = ";"
)

// Summary sums up the collection.
type Summary struct {
	Albums, Tracks int
	Length         time.Duration
	Formats        []Tally // by codec, most first; "" is unknown
	Decades        []Tally // oldest first, then NoYear; the name is the number
	Genres         []Tally // most first
	Months         []Tally // albums added, oldest first, "2026-03"
	Undated        int     // albums without a date added
}

// Tally is how many albums share a name.
type Tally struct {
	Name  string
	Count int
}

// Stats counts the albums; the months of growth end with the one of now.
func Stats(cards []model.Card, now time.Time) Summary {
	out := Summary{Albums: len(cards)}
	formats, decades, genres := map[string]int{}, map[int]int{}, map[string]int{}
	for _, c := range cards {
		out.Tracks += c.Tracks
		out.Length += c.Length
		formats[c.Codec]++
		decades[Decade(c.Year)]++
		countGenres(genres, c.Genre)
	}

	out.Formats = ranked(formats)
	out.Genres = ranked(oneSpelling(genres))
	out.Decades = byDecade(decades)
	out.Months, out.Undated = growth(cards, now)
	return out
}

// Genres splits the genres of an album as the catalogue joins them.
func Genres(joined string) []string {
	var out []string
	for name := range strings.SplitSeq(joined, genreSep) {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// countGenres counts an album once for each of its genres, however it
// spells them: "Rock; Pop; rock" is one Rock and one Pop.
func countGenres(counts map[string]int, joined string) {
	names := Genres(joined)
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	for _, name := range slices.CompactFunc(names, strings.EqualFold) {
		counts[name]++
	}
}

// oneSpelling adds up names that differ in case only, under the most
// frequent one: "Rock" 7, "rock" 2 is "Rock" 9.
func oneSpelling(counts map[string]int) map[string]int {
	out, best := map[string]int{}, map[string]string{}
	for _, t := range ranked(counts) {
		key := strings.ToLower(t.Name)
		if best[key] == "" {
			best[key] = t.Name
		}
		out[best[key]] += t.Count
	}
	return out
}

// ranked orders names by their count, equal ones by name.
func ranked(counts map[string]int) []Tally {
	out := make([]Tally, 0, len(counts))
	for name, n := range counts {
		out = append(out, Tally{name, n})
	}
	slices.SortFunc(out, func(a, b Tally) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name)) })
	return out
}

// byDecade orders the decades by time, albums without a year last.
func byDecade(counts map[int]int) []Tally {
	decades := slices.Sorted(maps.Keys(counts))
	if len(decades) > 0 && decades[0] == NoYear {
		decades = append(decades[1:], NoYear)
	}

	out := make([]Tally, len(decades))
	for i, d := range decades {
		out[i] = Tally{strconv.Itoa(d), counts[d]}
	}
	return out
}

// growth counts the albums added in each of the last months, and those
// without a date.
func growth(cards []model.Card, now time.Time) (months []Tally, undated int) {
	// From the first of the month: a month before 31 March is not 3 March.
	first := time.Date(now.Year(), now.Month()-growthMonths+1, 1, 0, 0, 0, 0, now.Location())
	counts := map[string]int{}
	for _, c := range cards {
		if c.Added.IsZero() {
			undated++
			continue
		}
		counts[c.Added.In(now.Location()).Format(monthName)]++
	}

	for i := range growthMonths {
		name := first.AddDate(0, i, 0).Format(monthName)
		months = append(months, Tally{name, counts[name]})
	}
	return months, undated
}

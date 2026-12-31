package web

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// The growth chart is drawn in its own units and stretched to the page.
const (
	plotHeight = 100
	slotWidth  = 10 // of a month
	barWidth   = 7
)

// topGenres is how many genres show before the list folds.
const topGenres = 10

type statsData struct {
	library.Summary
	Health []share
	Bars   []barChart
	Growth growthChart
}

// barChart is one chart of rows: a name, its albums and a bar.
type barChart struct {
	Title, Column string // keys of texts
	Rows          []barRow
	Rest          []barRow // folded, below More
	More          string   // key of a text
}

type barRow struct {
	Name    string // in the language of the page
	Link    string // to the library with this filter, or ""
	Count   int
	Width   int    // in percent of the longest bar
	Percent string // of all albums
}

type growthChart struct {
	Width, Height, BarWidth, SlotWidth int
	Top, Half                          int // of the value axis
	Bars                               []monthBar
	First, Middle, Last                string
}

// Any says whether some month has an album: else there is nothing to draw.
func (g growthChart) Any() bool {
	return slices.ContainsFunc(g.Bars, func(m monthBar) bool { return m.Count > 0 })
}

type monthBar struct {
	library.Tally
	Slot, X, Y, Height int
}

func (s *server) stats(w http.ResponseWriter, r *http.Request) {
	cards, err := s.Library.Cards()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	lang, sum := langOf(r), library.Stats(cards, time.Now())
	genres := rows(sum.Genres, sum.Albums, func(row *barRow) { row.Link = genreURL(row.Name) })
	shown := min(topGenres, len(genres))
	data := statsData{Summary: sum, Health: health(cards), Growth: plot(sum.Months), Bars: []barChart{
		{Title: "stats.decades", Column: "wall.decade", Rows: rows(sum.Decades, sum.Albums, func(row *barRow) {
			row.Name, row.Link = facetName(lang, row.Name), "/bibliothek?jahrzehnt="+row.Name
		})},
		{Title: "stats.formats", Column: "stats.format", Rows: rows(sum.Formats, sum.Albums, func(row *barRow) { row.Name = formatName(lang, row.Name) })},
		{Title: "stats.genres", Column: "stats.genre", Rows: genres[:shown], Rest: genres[shown:], More: "stats.moregenres"},
	}}
	s.render(w, r, "auswertung", "stats.title", data)
}

// share is how much of the collection is in good order in one way.
type share struct {
	Key     string
	Percent int
}

// health says what share of the collection is in good order.
func health(cards []model.Card) []share {
	var lossless, words, complete, covered int
	for _, c := range cards {
		if c.Quality == model.QualityHiRes || c.Quality == model.QualityLossless {
			lossless++
		}
		if c.Words != model.WordsPartial && c.Words != model.WordsMissing {
			words++
		}
		if c.Expected == 0 || c.Tracks >= c.Expected {
			complete++
		}
		if c.Color != "" {
			covered++
		}
	}
	pct := func(n int) int { return n * 100 / max(len(cards), 1) }
	return []share{{"health.lossless", pct(lossless)}, {"health.words", pct(words)}, {"health.complete", pct(complete)}, {"health.cover", pct(covered)}}
}

// rows makes the bars of a chart; mark names each and may link it.
func rows(tallies []library.Tally, albums int, mark func(*barRow)) []barRow {
	longest := 1
	for _, t := range tallies {
		longest = max(longest, t.Count)
	}

	out := make([]barRow, len(tallies))
	for i, t := range tallies {
		out[i] = barRow{Name: t.Name, Count: t.Count, Width: t.Count * 100 / longest, Percent: ofAll(t.Count, albums)}
		mark(&out[i])
	}
	return out
}

// ofAll is a share in percent as text; one that rounds to nothing is "<1".
func ofAll(count, all int) string {
	if count > 0 && count*100 < all {
		return "<1"
	}
	return strconv.Itoa(count * 100 / max(all, 1))
}

// plot places one bar per month below a top the axis can halve.
func plot(months []library.Tally) growthChart {
	most := slices.MaxFunc(months, func(a, b library.Tally) int { return a.Count - b.Count }).Count
	top := max(most+most%2, 2)

	out := growthChart{Width: len(months) * slotWidth, Height: plotHeight, BarWidth: barWidth, SlotWidth: slotWidth,
		Top: top, Half: top / 2, First: months[0].Name, Middle: months[len(months)/2].Name, Last: months[len(months)-1].Name}
	for i, m := range months {
		// A month with albums shows at least a sliver.
		height := (m.Count*plotHeight + top - 1) / top
		out.Bars = append(out.Bars, monthBar{Tally: m, Slot: i * slotWidth, X: i*slotWidth + (slotWidth-barWidth)/2,
			Y: plotHeight - height, Height: height})
	}
	return out
}

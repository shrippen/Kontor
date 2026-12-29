package checks

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ShelfBook is a book a library has, or one that waits for it.
type ShelfBook struct {
	ASIN, Part, Title string
}

var (
	oneNumber = regexp.MustCompile(`^\d+(\.\d+)?$`)
	numberRun = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*-\s*(\d+(?:\.\d+)?)$`)
)

// widestRun caps what one omnibus may cover, against "1-1000000".
const widestRun = 200

// Volumes tells what a library has of a series and lacks. A number counts
// once, whatever its editions:
//
//	Audible: 1, 1 (abridged), 2, 3 (next year), "1-3"   shelf: "1"
//	 ─► 1 of 2, missing 2, coming 3, bundle "1-3"
//
// ours are the books of the series, by ASIN also any other of the library;
// today is "2026-12-29".
func Volumes(answer model.SeriesAnswer, ours []ShelfBook, today string) model.SeriesState {
	var out model.SeriesState
	numbered := map[float64][]model.ShopVolume{}
	apart := map[string]bool{}
	var shown []model.ShopVolume
	for _, v := range answer.Volumes {
		if v.Language != "" && len(answer.Languages) > 0 && !slices.Contains(answer.Languages, v.Language) {
			continue
		}
		shown = append(shown, v)
		if oneNumber.MatchString(v.Part) {
			n := number(v.Part)
			numbered[n] = append(numbered[n], v)
			continue
		}

		key := v.Part + "\n" + wrkit.TitleKey(v.Title)
		if v.Date == "" || apart[key] {
			continue
		}
		apart[key] = true
		if v.Part == "" {
			out.Unnumbered = append(out.Unnumbered, v)
			continue
		}
		out.Bundles = append(out.Bundles, v)
	}

	has := hadNumbers(shown, ours)
	for _, n := range slices.Sorted(maps.Keys(numbered)) {
		countNumber(&out, numbered[n], has[n], today)
	}
	return out
}

// countNumber adds one number of the series; had says the library has it.
func countNumber(out *model.SeriesState, editions []model.ShopVolume, had bool, today string) {
	slices.SortFunc(editions, func(a, b model.ShopVolume) int {
		return cmp.Or(cmp.Compare(editionRank(a, today), editionRank(b, today)), cmp.Compare(a.Date, b.Date), cmp.Compare(a.ASIN, b.ASIN))
	})
	best := editions[0]
	switch {
	case had:
		out.Have++
		out.All++
	case editionRank(best, today) < comingRank:
		out.Missing = append(out.Missing, best)
		out.All++
	case editionRank(best, today) < undatedRank:
		out.Coming = append(out.Coming, best)
	}
}

// Ranks of editions, the best to link first.
const (
	wholeRank = iota
	abridgedRank
	comingRank
	undatedRank
)

func editionRank(v model.ShopVolume, today string) int {
	switch {
	case v.Date == "":
		return undatedRank
	case v.Date > today:
		return comingRank
	case v.Abridged:
		return abridgedRank
	}
	return wholeRank
}

// hadNumbers are the numbers the library has: by the part of its books, and by what
// Audible calls the books with their ASIN or title.
func hadNumbers(volumes []model.ShopVolume, ours []ShelfBook) map[float64]bool {
	asins, titles := map[string]bool{}, map[string]bool{}
	out := map[float64]bool{}
	for _, book := range ours {
		if book.ASIN != "" {
			asins[book.ASIN] = true
		}
		if book.Title != "" {
			titles[wrkit.TitleKey(book.Title)] = true
		}
		covered(out, book.Part)
	}
	for _, v := range volumes {
		if asins[v.ASIN] || titles[wrkit.TitleKey(v.Title)] {
			covered(out, v.Part)
		}
	}
	return out
}

// covered adds the numbers of a part: "2.5" is one, "1-3" is 1, 2 and 3.
func covered(into map[float64]bool, part string) {
	if oneNumber.MatchString(part) {
		into[number(part)] = true
		return
	}
	run := numberRun.FindStringSubmatch(part)
	if run == nil {
		return
	}
	from, to := number(run[1]), number(run[2])
	if to-from > widestRun {
		return
	}
	into[from], into[to] = true, true
	for n := float64(int(from)) + 1; n < to; n++ {
		into[n] = true
	}
}

// number reads digits with at most one point, which parse.
func number(text string) float64 {
	n, _ := strconv.ParseFloat(text, 64)
	return n
}

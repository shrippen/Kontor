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

// widestRun caps what one omnibus may cover, against "1-1000000"; mostNumber
// its numbers, as counting up stands still at huge ones.
const (
	widestRun  = 200
	mostNumber = 100_000
)

// Volumes tells what a library has of a series and lacks, for each series
// Audible parts it into. A number counts once, whatever its editions:
//
//	Audible: 1, 1 (abridged), 2, 3 (next year), "1-3"   shelf: "1"
//	 ─► 1 of 2, missing 2, coming 3, bundle "1-3"
//
// What an earlier row has is not counted again. ours are the books of the
// series, by ASIN also any other of the library; today is "2026-12-29".
func Volumes(answer model.SeriesAnswer, ours []ShelfBook, today string) []model.SeriesState {
	has := hadNumbers(answer.Rows, ours)
	before := map[string]bool{} // ASINs of the rows so far
	var out []model.SeriesState
	for i, row := range answer.Rows {
		out = append(out, rowState(row, has[i], before, today))
		for _, v := range row.Volumes {
			before[v.ASIN] = true
		}
	}
	return out
}

func rowState(row model.ShopRow, has map[float64]bool, before map[string]bool, today string) model.SeriesState {
	out := model.SeriesState{Name: row.Name}
	numbered := map[float64][]model.ShopVolume{}
	listed := map[float64]bool{} // numbers an earlier row has
	apart := map[string]bool{}
	for _, v := range row.Volumes {
		if v.Language != "" && len(row.Languages) > 0 && !slices.Contains(row.Languages, v.Language) {
			continue
		}
		if oneNumber.MatchString(v.Part) {
			n := number(v.Part)
			numbered[n] = append(numbered[n], v)
			listed[n] = listed[n] || before[v.ASIN]
			continue
		}

		key := v.Part + "\n" + wrkit.TitleKey(v.Title)
		if v.Date == "" || apart[key] || before[v.ASIN] {
			continue
		}
		apart[key] = true
		if v.Part == "" {
			out.Unnumbered = append(out.Unnumbered, v)
			continue
		}
		out.Bundles = append(out.Bundles, v)
	}

	for _, n := range slices.Sorted(maps.Keys(numbered)) {
		if !listed[n] {
			countNumber(&out, numbered[n], has[n], today)
		}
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

// volumeAt is a number in a row of the answer.
type volumeAt struct {
	row  int
	part string
}

// hadNumbers are the numbers the library has of each row. A book whose ASIN
// Audible names counts with Audible's number, as the shelf may number another
// series ("City Watch" 1 is "Discworld" 8), else with its own. Any other book
// counts with its own, or without one by its title, if only one volume has it.
func hadNumbers(rows []model.ShopRow, ours []ShelfBook) []map[float64]bool {
	asins, titles := places(rows)
	out := make([]map[float64]bool, len(rows))
	for i := range out {
		out[i] = map[float64]bool{}
	}
	if len(rows) == 0 {
		return out
	}

	for _, book := range ours {
		found := asins[book.ASIN]
		for _, at := range found {
			part := at.part
			if !numbered(part) {
				part = book.Part
			}
			covered(out[at.row], part)
		}
		if len(found) > 0 {
			continue
		}
		covered(out[rowOf(rows, book.Part)], book.Part)

		if numbered(book.Part) || book.Title == "" {
			continue
		}
		if same := titles[wrkit.TitleKey(book.Title)]; len(same) == 1 {
			for at := range same {
				covered(out[at.row], at.part)
			}
		}
	}
	return out
}

// rowOf is the one row that has a number of this part, else the first:
//
//	rows {5, 6}, {55, 56}   "56" ─► second
func rowOf(rows []model.ShopRow, part string) int {
	// Asked of every book of the library, most of which name no number.
	if len(rows) == 1 || !numbered(part) {
		return 0
	}
	ours := map[float64]bool{}
	covered(ours, part)

	var found []int
	for i, row := range rows {
		theirs := map[float64]bool{}
		for _, v := range row.Volumes {
			covered(theirs, v.Part)
		}
		for n := range ours {
			if theirs[n] {
				found = append(found, i)
				break
			}
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return 0
}

// places are the volumes of the rows by their ASIN, and the numbers each title
// has.
func places(rows []model.ShopRow) (asins map[string][]volumeAt, titles map[string]map[volumeAt]bool) {
	asins, titles = map[string][]volumeAt{}, map[string]map[volumeAt]bool{}
	for i, row := range rows {
		for _, v := range row.Volumes {
			if v.ASIN != "" {
				asins[v.ASIN] = append(asins[v.ASIN], volumeAt{i, v.Part})
			}
			if !numbered(v.Part) {
				continue
			}
			key := wrkit.TitleKey(v.Title)
			if titles[key] == nil {
				titles[key] = map[volumeAt]bool{}
			}
			titles[key][volumeAt{i, v.Part}] = true
		}
	}
	return asins, titles
}

// numbered says whether a part is a number or a run of them.
func numbered(part string) bool { return oneNumber.MatchString(part) || numberRun.MatchString(part) }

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
	if to-from > widestRun || to > mostNumber || from > mostNumber {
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

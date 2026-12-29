package checks

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

func vol(asin, part, date string) model.ShopVolume {
	return model.ShopVolume{ASIN: asin, Title: "T " + asin, Part: part, Language: "german", Date: date}
}

func retitled(v model.ShopVolume, title string) model.ShopVolume {
	v.Title = title
	return v
}

func asins(volumes []model.ShopVolume) []string {
	var out []string
	for _, v := range volumes {
		out = append(out, v.ASIN)
	}
	return out
}

func TestVolumes(t *testing.T) {
	const out, soon, later = "2020-01-01", "2027-03-14", "2028-01-01"
	abridged := func(v model.ShopVolume) model.ShopVolume { v.Abridged = true; return v }
	english := func(v model.ShopVolume) model.ShopVolume { v.Language = "english"; return v }

	for name, c := range map[string]struct {
		volumes                              []model.ShopVolume
		ours                                 []ShelfBook
		have, all                            int
		missing, coming, bundles, unnumbered []string
	}{
		"editions count once": {
			volumes: []model.ShopVolume{vol("a", "1", out), abridged(vol("b", "1", out)), abridged(vol("c", "2", "2019-01-01")), vol("d", "2", out)},
			ours:    []ShelfBook{{Part: "1"}}, have: 1, all: 2, missing: []string{"d"}},
		"announced only if nothing is out": {
			volumes: []model.ShopVolume{vol("a", "1", out), vol("b", "1", later), vol("c", "2", later), vol("d", "2", soon), vol("e", "3", "")},
			all:     1, missing: []string{"a"}, coming: []string{"d"}},
		"out today": {volumes: []model.ShopVolume{vol("a", "1", "2026-12-29")}, all: 1, missing: []string{"a"}},
		"half numbers, in order": {
			volumes: []model.ShopVolume{vol("a", "10", out), vol("b", "2.5", out), vol("c", "2", out)},
			ours:    []ShelfBook{{Part: "02"}}, have: 1, all: 3, missing: []string{"b", "a"}},
		"other languages": {
			volumes: []model.ShopVolume{vol("a", "1", out), english(vol("b", "2", out))},
			all:     1, missing: []string{"a"}},
		"bundles and unnumbered apart": {
			volumes: []model.ShopVolume{vol("a", "1-3", out), vol("b", "", out), vol("c", "1", out), vol("d", "1, 2", out)},
			all:     1, missing: []string{"c"}, bundles: []string{"a", "d"}, unnumbered: []string{"b"}},
		"omnibus on the shelf, by part": {
			volumes: []model.ShopVolume{vol("a", "1", out), vol("b", "2", out), vol("c", "3", out), vol("d", "4", out), vol("e", "2.5", out)},
			ours:    []ShelfBook{{Part: "1-3"}}, have: 3, all: 5, missing: []string{"e", "d"}},
		"omnibus on the shelf, by ASIN": {
			volumes: []model.ShopVolume{vol("a", "1", out), vol("b", "2", out), vol("o", "1-2", out)},
			ours:    []ShelfBook{{ASIN: "o"}}, have: 2, all: 2, bundles: []string{"o"}},
		"no part: by ASIN or title": {
			volumes: []model.ShopVolume{vol("a", "1", out), vol("b", "2", out), vol("c", "3", out)},
			ours:    []ShelfBook{{ASIN: "a"}, {Title: "t B!"}}, have: 2, all: 3, missing: []string{"c"}},
		"volumes of one title": {
			volumes: []model.ShopVolume{retitled(vol("a", "1", out), "Monte"), retitled(vol("b", "2", out), "Monte")},
			ours:    []ShelfBook{{ASIN: "a", Part: "1", Title: "Monte"}}, have: 1, all: 2, missing: []string{"b"}},
		"a title two volumes have says nothing": {
			volumes: []model.ShopVolume{retitled(vol("a", "1", out), "Monte"), retitled(vol("b", "2", out), "Monte")},
			ours:    []ShelfBook{{Title: "Monte"}}, all: 2, missing: []string{"a", "b"}},
		"a number or a known ASIN beat the title": {
			volumes: []model.ShopVolume{vol("a", "1", out), vol("b", "2", out), vol("c", "3", out)},
			ours:    []ShelfBook{{Part: "1", Title: "T b"}, {ASIN: "a", Title: "T c"}}, have: 1, all: 3, missing: []string{"b", "c"}},
		"a run too wide is not one": {
			volumes: []model.ShopVolume{vol("a", "1", out)}, ours: []ShelfBook{{Part: "0-1000000"}}, all: 1, have: 0, missing: []string{"a"}},
	} {
		row := model.ShopRow{Languages: []string{"german"}, Volumes: c.volumes}
		got := Volumes(model.SeriesAnswer{Rows: []model.ShopRow{row}}, c.ours, "2026-12-29")[0]
		if got.Have != c.have || got.All != c.all || !slices.Equal(asins(got.Missing), c.missing) || !slices.Equal(asins(got.Coming), c.coming) ||
			!slices.Equal(asins(got.Bundles), c.bundles) || !slices.Equal(asins(got.Unnumbered), c.unnumbered) {
			t.Errorf("%s: %d of %d, missing %v, coming %v, bundles %v, unnumbered %v", name, got.Have, got.All,
				asins(got.Missing), asins(got.Coming), asins(got.Bundles), asins(got.Unnumbered))
		}
	}
}

// Numbers from tags or Audible may be so big that counting up does not move.
func TestHugeNumbers(t *testing.T) {
	Volumes(model.SeriesAnswer{Rows: []model.ShopRow{{Volumes: []model.ShopVolume{vol("a", "1", "2020-01-01")}}}},
		[]ShelfBook{{Part: "100000000000000000-100000000000000100"}}, "2026-12-29")
}

// Each series at Audible has its numbers; what two share shows once.
func TestSeveralRows(t *testing.T) {
	const out = "2020-01-01"
	got := Volumes(model.SeriesAnswer{Rows: []model.ShopRow{
		{Name: "One", Volumes: []model.ShopVolume{vol("a", "1", out), vol("b", "2", out), vol("x", "", out)}},
		{Name: "Two", Volumes: []model.ShopVolume{vol("b", "1", out), vol("c", "2", out), vol("d", "3", out), vol("x", "", out)}},
	}}, []ShelfBook{{ASIN: "a", Part: "1"}, {ASIN: "c", Part: "2"}}, "2026-12-29")
	one, two := got[0], got[1]
	if one.Name != "One" || one.Have != 1 || one.All != 2 || !slices.Equal(asins(one.Missing), []string{"b"}) || len(one.Unnumbered) != 1 {
		t.Errorf("first: %+v", one)
	}
	if two.Name != "Two" || two.Have != 1 || two.All != 2 || !slices.Equal(asins(two.Missing), []string{"d"}) || len(two.Unnumbered) != 0 {
		t.Errorf("second: %+v", two)
	}
}

// Where Audible numbers the book of an ASIN, the number on the shelf says
// nothing: "City Watch" 1 is "Discworld" 8.
func TestShopNumberCounts(t *testing.T) {
	const out = "2020-01-01"
	row := model.ShopRow{Volumes: []model.ShopVolume{vol("a", "1", out), vol("h", "8", out), vol("u", "", out), vol("t", "9", out)}}
	got := Volumes(model.SeriesAnswer{Rows: []model.ShopRow{row}},
		[]ShelfBook{{ASIN: "h", Part: "1"}, {ASIN: "u", Part: "9"}}, "2026-12-29")[0]
	// "u" has no number at Audible: that of the shelf counts.
	if got.Have != 2 || got.All != 3 || !slices.Equal(asins(got.Missing), []string{"a"}) {
		t.Errorf("%d of %d, missing %v", got.Have, got.All, asins(got.Missing))
	}
}

// A book Audible does not name counts in the one row that has its number.
func TestRowOfItsNumber(t *testing.T) {
	const out = "2020-01-01"
	rows := []model.ShopRow{
		{Volumes: []model.ShopVolume{vol("a", "5", out), vol("b", "6", out), vol("x", "70", out)}},
		{Volumes: []model.ShopVolume{vol("c", "55", out), vol("d", "56", out), vol("e", "57", out), vol("y", "70", out)}},
	}
	for name, c := range map[string]struct {
		book   ShelfBook
		first  []string // what the rows lack
		second []string
	}{
		"no ASIN":            {ShelfBook{Part: "56"}, []string{"x"}, []string{"e", "y"}},
		"an unknown ASIN":    {ShelfBook{ASIN: "z", Part: "56"}, []string{"x"}, []string{"e", "y"}},
		"a run":              {ShelfBook{Part: "56-57"}, []string{"x"}, []string{"y"}},
		"a number both have": {ShelfBook{Part: "70"}, nil, []string{"d", "e", "y"}},
	} {
		ours := []ShelfBook{{ASIN: "a", Part: "5"}, {ASIN: "b", Part: "6"}, {ASIN: "c", Part: "55"}, c.book}
		got := Volumes(model.SeriesAnswer{Rows: rows}, ours, "2026-12-29")
		if !slices.Equal(asins(got[0].Missing), c.first) || !slices.Equal(asins(got[1].Missing), c.second) {
			t.Errorf("%s: missing %v and %v", name, asins(got[0].Missing), asins(got[1].Missing))
		}
	}
}

// Most books of a library are of other series; they must cost next to nothing.
func TestVolumesQuick(t *testing.T) {
	const budget = 200 * time.Millisecond
	row := model.ShopRow{Name: "Sea"}
	for n := range 300 {
		row.Volumes = append(row.Volumes, model.ShopVolume{ASIN: fmt.Sprint("S", n), Part: fmt.Sprint(n + 1), Title: "Sea", Date: "2020-01-01"})
	}
	var ours []ShelfBook
	for n := range 5000 {
		ours = append(ours, ShelfBook{ASIN: fmt.Sprint("O", n)})
	}

	started := time.Now()
	Volumes(model.SeriesAnswer{Rows: []model.ShopRow{row, row}}, ours, "2026-12-29")
	if took := time.Since(started); took > budget {
		t.Errorf("%s, allowed are %s", took, budget)
	}
}

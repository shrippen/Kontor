package checks

import (
	"slices"
	"testing"

	"kontor/internal/model"
)

func vol(asin, part, date string) model.ShopVolume {
	return model.ShopVolume{ASIN: asin, Title: "T " + asin, Part: part, Language: "german", Date: date}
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
		"a run too wide is not one": {
			volumes: []model.ShopVolume{vol("a", "1", out)}, ours: []ShelfBook{{Part: "0-1000000"}}, all: 1, have: 0, missing: []string{"a"}},
	} {
		got := Volumes(model.SeriesAnswer{Languages: []string{"german"}, Volumes: c.volumes}, c.ours, "2026-12-29")
		if got.Have != c.have || got.All != c.all || !slices.Equal(asins(got.Missing), c.missing) || !slices.Equal(asins(got.Coming), c.coming) ||
			!slices.Equal(asins(got.Bundles), c.bundles) || !slices.Equal(asins(got.Unnumbered), c.unnumbered) {
			t.Errorf("%s: %d of %d, missing %v, coming %v, bundles %v, unnumbered %v", name, got.Have, got.All,
				asins(got.Missing), asins(got.Coming), asins(got.Bundles), asins(got.Unnumbered))
		}
	}
}

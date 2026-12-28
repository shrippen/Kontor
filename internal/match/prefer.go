package match

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// Prefer orders editions that match a folder equally well, the better one
// first; 0 where nothing tells them apart. What a file of the folder names
// goes before what the owner prefers:
//
//	release ID ─► barcode ─► catalogue number ─► status ─► country ─► format ─► date
func Prefer(file model.Tags, wanted settings.PreferRelease) func(a, b model.Edition) int {
	named := Named(file)
	return func(a, b model.Edition) int {
		return cmp.Or(
			named(a, b),
			cmp.Compare(place(wanted.Status, equals(a.Status)), place(wanted.Status, equals(b.Status))),
			cmp.Compare(place(wanted.Country, equals(a.Country)), place(wanted.Country, equals(b.Country))),
			cmp.Compare(place(wanted.Format, holds(a)), place(wanted.Format, holds(b))),
			byDate(wanted.Date, a.Date, b.Date),
		)
	}
}

// Named is the first part of Prefer: the edition a file names goes first.
func Named(file model.Tags) func(a, b model.Edition) int {
	release := wrkit.Get(file, model.TagReleaseID)
	barcode := bare(wrkit.Get(file, model.TagBarcode))
	catalog := wrkit.Get(file, model.TagCatalogNumber)

	names := []func(model.Edition) bool{
		func(e model.Edition) bool { return release != "" && strings.EqualFold(e.ID, release) },
		func(e model.Edition) bool { return barcode != "" && bare(e.Barcode) == barcode },
		func(e model.Edition) bool {
			return catalog != "" && slices.ContainsFunc(e.CatalogNumbers, equals(catalog))
		},
	}
	return func(a, b model.Edition) int {
		for _, is := range names {
			if x, y := is(a), is(b); x != y {
				if x {
					return -1
				}
				return 1
			}
		}
		return 0
	}
}

// place is where the first of wanted that fits stands, after all of them when
// none does.
func place(wanted []string, fits func(string) bool) int {
	if at := slices.IndexFunc(wanted, fits); at >= 0 {
		return at
	}
	return len(wanted)
}

func equals(value string) func(string) bool {
	return func(other string) bool { return strings.EqualFold(value, other) }
}

// holds says whether a disc of the edition is of this family of formats:
// "CD" holds "Enhanced CD" and "SHM-CD", not "SACD".
func holds(e model.Edition) func(string) bool {
	return func(family string) bool {
		family = strings.ToLower(family)
		return slices.ContainsFunc(e.Formats, func(format string) bool {
			format = strings.ToLower(format)
			return format == family || strings.HasSuffix(format, " "+family) || strings.HasSuffix(format, "-"+family)
		})
	}
}

// byDate puts editions without a date last.
func byDate(wanted settings.ReleaseDate, a, b string) int {
	switch {
	case wanted == settings.DateLatest:
		return cmp.Compare(b, a)
	case wanted != settings.DateEarliest:
		return 0
	case wrkit.Sooner(a, b):
		return -1
	case wrkit.Sooner(b, a):
		return 1
	}
	return 0
}

// bare is a barcode without the leading zeros: a UPC is an EAN with one.
func bare(barcode string) string { return strings.TrimLeft(barcode, "0") }

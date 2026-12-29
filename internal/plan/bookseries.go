package plan

import (
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Series and part of a book can be changed only if all its files speak of the
// same one series, or of none. Else writing one would drop what another tag
// says.

// ErrSeriesUnclear means series or part were to change where the files speak of
// several.
var ErrSeriesUnclear = model.BadInput("the files name several series or parts")

// SeriesUnclear says whether series and part of a book of these files must be
// left as they are. In doubt they must.
//
//	SERIES "Saga" PART "1", MVNM "saga #1" ─► false
//	SERIES "Saga; All Books" ─► true      PART "3" without a series ─► true
func SeriesUnclear(files []model.Tags) bool {
	var first model.BookSeries
	for i, tags := range files {
		one, clear := soleSeries(tags)
		if !clear || i > 0 && one != first {
			return true
		}
		first = one
	}
	return false
}

// soleSeries is the one series all tags of a file speak of, its name in the
// form to compare, and whether there is only that. ReadBook must read it too:
// a number it misses would be lost.
func soleSeries(tags model.Tags) (model.BookSeries, bool) {
	names, parts := map[string]bool{}, map[string]bool{}
	for _, tag := range seriesTags {
		for _, one := range entries(tags, tag) {
			name, part := model.SplitSeries(one)
			if name != "" {
				names[model.AnyCaseForm(name)] = true
			}
			if part != "" {
				parts[part] = true
			}
		}
	}
	for _, tag := range partTags {
		for _, part := range entries(tags, tag) {
			parts[part] = true
		}
	}

	var out model.BookSeries
	read := ReadBook(tags).Series
	switch {
	case len(names) > 1 || len(parts) > 1:
		return out, false
	case len(names) == 0:
		return out, len(parts) == 0
	case len(read) == 0 || !names[model.AnyCaseForm(read[0].Name)]:
		return out, false
	}
	out = model.BookSeries{Name: model.AnyCaseForm(read[0].Name), Part: read[0].Part}
	return out, len(parts) == 0 && out.Part == "" || parts[out.Part]
}

// entries are what a tag lists, in several values or with semicolons; none if
// all is blank.
func entries(tags model.Tags, name string) (out []string) {
	values := wrkit.Values(tags, name)
	if strings.TrimSpace(strings.Join(values, "")) == "" {
		return nil
	}
	for _, value := range values {
		for one := range strings.SplitSeq(value, ";") {
			out = append(out, strings.TrimSpace(one))
		}
	}
	return out
}

// seriesKept refuses to change series or part where they are unclear.
func seriesKept(b BookEditing) error {
	if slices.Equal(b.Was.Series, b.Now.Series) {
		return nil
	}
	var files []model.Tags
	for _, wish := range b.Tracks {
		files = append(files, wish.Track.Tags)
	}
	if SeriesUnclear(files) {
		return ErrSeriesUnclear
	}
	return nil
}

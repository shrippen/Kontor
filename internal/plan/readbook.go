package plan

import (
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// tagAudibleASIN is read where ASIN is missing.
const tagAudibleASIN = "AUDIBLE_ASIN"

// ReadBook is the reverse of BookTags: what the tags of an audio file say of
// its book. Files tagged for audiobookshelf by others may name the series as
// show, movement or grouping. The title is that of the album; Date is a year.
func ReadBook(tags model.Tags) model.Book {
	book := model.Book{
		Title:       firstTag(tags, model.TagAlbum),
		Authors:     SplitPeople(anyTag(tags, model.TagArtist, model.TagAlbumArtist)),
		Narrators:   SplitPeople(wrkit.Values(tags, model.TagComposer)),
		ASIN:        firstTag(tags, model.TagASIN, tagAudibleASIN),
		Language:    firstTag(tags, model.TagLanguage),
		Description: firstTag(tags, tagDescItem, tagDescription, tagComment),
	}
	if year := wrkit.Year(tags, model.TagDate); year > 0 {
		book.Date = strconv.Itoa(year)
	}

	// "Fog Saga #2; All Books #7" is in two; the first is the main one.
	if all := allSeries(tags); len(all) > 0 {
		book.Series = all[:1]
	}
	return book
}

// episodeOf names the series a part tag belongs to, where it has one.
var episodeOf = map[string]string{tagEpisode: tagShow, tagMovementNo: tagMovement}

// allSeries are the series of a file:
//
//	SERIES "Saga", "All Books"  SERIES-PART "1", "7" (or "1; 7")
//	SERIES "Saga #1; All Books #7"
func allSeries(tags model.Tags) []model.BookSeries {
	out := seriesIn(anyTag(tags, seriesTags...))
	if len(out) == 0 {
		return nil
	}
	for i, part := range partsOf(tags, out[0].Name) {
		if i < len(out) && part != "" {
			out[i].Part = part
		}
	}
	return out
}

// seriesIn are the series these values name, each with the number in its name.
func seriesIn(values []string) (out []model.BookSeries) {
	for _, value := range values {
		for one := range strings.SplitSeq(value, seriesSep) {
			name, part := model.SplitSeries(strings.TrimSpace(one))
			if name != "" {
				out = append(out, model.BookSeries{Name: name, Part: part})
			}
		}
	}
	return out
}

// partsOf are the parts that pair with the series by their position; "" where
// there is none. The part of a show or movement that is not the main series
// says nothing of it.
func partsOf(tags model.Tags, main string) (out []string) {
	for _, tag := range partTags {
		values := anyTag(tags, tag)
		if other := seriesIn(anyTag(tags, episodeOf[tag])); values == nil || len(other) > 0 && other[0].Name != main {
			continue
		}
		for _, value := range values {
			for part := range strings.SplitSeq(value, seriesSep) {
				out = append(out, strings.TrimSpace(part))
			}
		}
		return out
	}
	return nil
}

// SplitPeople parts names that stand together: "Ann; Bob". A comma parts
// nothing: "Lee, Ann" is one person.
func SplitPeople(values []string) []string {
	var out []string
	for _, value := range values {
		for name := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ';' || r == '\n' }) {
			if name = strings.TrimSpace(name); name != "" && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// firstTag is the first value among these tags that is not blank.
func firstTag(tags model.Tags, names ...string) string {
	for _, value := range anyTag(tags, names...) {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// anyTag are the values of the first of these tags that has any.
func anyTag(tags model.Tags, names ...string) []string {
	for _, name := range names {
		values := wrkit.Values(tags, name)
		if strings.TrimSpace(strings.Join(values, "")) != "" {
			return values
		}
	}
	return nil
}

package plan

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Tags audiobookshelf takes for others that are missing. BookTags writes none
// of them.
const (
	tagMovement     = "MOVEMENTNAME"
	tagMovementPart = "MOVEMENTNUMBER"
	tagPart         = "PART"
	tagAudibleASIN  = "AUDIBLE_ASIN"
)

// numbered finds the part in a name such as "Fog Saga #2.5".
var numbered = regexp.MustCompile(`^(.*\S)\s*#\s*(\d\S*)$`)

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
	name, _, _ := strings.Cut(firstTag(tags, model.TagSeries, tagShow, tagMovement, tagGrouping), ";")
	part := firstTag(tags, model.TagSeriesPart, tagEpisode, tagMovementPart, tagPart)
	if found := numbered.FindStringSubmatch(name); found != nil {
		name = found[1]
		if part == "" {
			part = found[2]
		}
	}
	if name = strings.TrimSpace(name); name != "" {
		book.Series = []model.BookSeries{{Name: name, Part: part}}
	}
	return book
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

package plan

import (
	"cmp"
	"regexp"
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
		Title:     firstTag(tags, model.TagAlbum),
		Authors:   SplitPeople(anyTag(tags, model.TagArtist, model.TagAlbumArtist)),
		Narrators: SplitPeople(wrkit.Values(tags, model.TagComposer)),
	}
	for _, t := range textTags {
		*t.at(&book) = firstTag(tags, t.names()...)
	}
	book.Publisher = cmp.Or(book.Publisher, copyrightPublisher(tags))
	if year := wrkit.Year(tags, model.TagDate); year > 0 {
		book.Date = strconv.Itoa(year)
	}

	// "Fog Saga #2; All Books #7" is in two; the first is the main one.
	name, _, _ := strings.Cut(firstTag(tags, seriesTags...), ";")
	name, number := model.SplitSeries(name)
	part := cmp.Or(firstTag(tags, partTags...), number)
	if name = strings.TrimSpace(name); name != "" {
		book.Series = []model.BookSeries{{Name: name, Part: part}}
	}
	return book
}

// rights is what a notice has and a name of a publisher does not, as in the
// files of Audible: "©2020 Ann (P)2020 Fog House".
var rights = regexp.MustCompile(`(?i)©|℗|\([cp]\)|copyright|\bcopr\b|rights reserved|rechte vorbehalten|(^|\D)\d{4}(\D|$)`)

// copyrightPublisher is the publisher audiobookshelf embeds as COPYRIGHT, or
// "" if any value of the tag states rights: it is emptied as a whole.
func copyrightPublisher(tags model.Tags) string {
	if slices.ContainsFunc(wrkit.Values(tags, model.TagCopyright), rights.MatchString) {
		return ""
	}
	return firstTag(tags, model.TagCopyright)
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

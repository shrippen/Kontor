package paths

import (
	"strconv"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// yes is the value of a field that only says whether something holds, as comp
// does.
const yes = "1"

// books is what a rule for audiobooks may name. It has no %aunique: only the
// music has a catalogue to compare with.
var books = vocabulary{
	fields: map[string]func(model.Tags) string{
		"asin":      tag(model.TagASIN),
		"author":    people(model.TagArtist),
		"haspart":   has(model.TagSeriesPart), // %if{$part,…} takes part 0 for none
		"inseries":  has(model.TagSeries),
		"language":  tag(model.TagLanguage),
		"narrator":  people(model.TagComposer),
		"part":      tag(model.TagSeriesPart), // "1", "2.5", "1-3"
		"publisher": tag(model.TagPublisher),
		"series":    tag(model.TagSeries),
		"subtitle":  tag(model.TagSubtitle),
		"title":     tag(model.TagAlbum),
		"year":      bookYear,
	},
	functions: map[string]function{
		"if": functions["if"], "title": functions["title"], "upper": functions["upper"], "lower": functions["lower"],
		"left": functions["left"], "right": functions["right"],
	},
	needs: []string{"author", "title"},
}

// people names all of them as in a sentence: "Ann, Bob".
func people(name string) func(model.Tags) string {
	return func(tags model.Tags) string { return strings.ReplaceAll(wrkit.Get(tags, name), model.PeopleSep, ", ") }
}

func has(name string) func(model.Tags) string {
	return func(tags model.Tags) string {
		if wrkit.Get(tags, name) == "" {
			return ""
		}
		return yes
	}
}

// bookYear is "" when not known, not "0000" as beets has it.
func bookYear(tags model.Tags) string {
	year := wrkit.Year(tags, model.TagDate)
	if year == 0 {
		return ""
	}
	return strconv.Itoa(year)
}

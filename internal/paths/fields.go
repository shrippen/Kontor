package paths

import (
	"fmt"
	"strings"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const variousArtists = "Various Artists"

// vocabulary is what a rule may name.
type vocabulary struct {
	fields    map[string]func(model.Tags) string
	functions map[string]function
	needs     []string // the fields without which there is no path
}

// albums is that of the music, books that of an audiobook (books.go).
var albums = vocabulary{fields: fields, functions: functions, needs: []string{"albumartist", "album", "title"}}

// fields are the names a rule of the music may use, spelled as in beets.
var fields = map[string]func(model.Tags) string{
	"album":         tag(model.TagAlbum),
	"albumartist":   tag(model.TagAlbumArtist),
	"albumdisambig": tag(model.TagAlbumComment),
	"albumtype":     tag(model.TagReleaseType), // the first, e.g. "album"
	"albumtypes":    all(model.TagReleaseType), // all, e.g. "album; soundtrack"
	"artist":        tag(model.TagArtist),
	"catalognum":    tag(model.TagCatalogNumber),
	"comp":          various, // "1" for various artists, else ""
	"composer":      tag(model.TagComposer),
	"country":       tag(model.TagReleaseCountry),
	"disc":          number(model.TagDisc),
	"disctitle":     tag(model.TagDiscSubtitle),
	"disctotal":     number("DISCTOTAL"),
	"genre":         tag(model.TagGenre),
	"label":         tag(model.TagLabel),
	"mb_albumid":    tag(model.TagReleaseID),
	"media":         tag(model.TagMedia),
	"original_year": year(model.TagOriginalDate),
	"title":         tag(model.TagTitle),
	"track":         number(model.TagTrack),
	"tracktotal":    number(model.TagTrackTotal),
	"year":          year(model.TagDate),
}

func tag(name string) func(model.Tags) string {
	return func(tags model.Tags) string { return wrkit.Get(tags, name) }
}

func all(name string) func(model.Tags) string {
	return func(tags model.Tags) string { return strings.Join(wrkit.Values(tags, name), "; ") }
}

// number has two digits, as in beets.
func number(name string) func(model.Tags) string {
	return func(tags model.Tags) string { return fmt.Sprintf("%02d", wrkit.Number(tags, name)) }
}

func year(name string) func(model.Tags) string {
	return func(tags model.Tags) string { return fmt.Sprintf("%04d", wrkit.Year(tags, name)) }
}

// Various says whether an album is by many artists.
func Various(tags model.Tags) bool {
	return wrkit.Get(tags, "MUSICBRAINZ_ALBUMARTISTID") == model.VariousArtistsID || wrkit.Get(tags, model.TagAlbumArtist) == variousArtists
}

func various(tags model.Tags) string {
	if Various(tags) {
		return "1"
	}
	return ""
}

// read takes all fields from the tags and makes them fit for a path: one
// Unicode form, no separators ("AC/DC" becomes "AC_DC").
func (v vocabulary) read(tags model.Tags) values {
	out := make(values, len(v.fields))
	for name, get := range v.fields {
		out[name] = strings.ReplaceAll(norm.NFC.String(get(tags)), "/", "_")
	}
	return out
}

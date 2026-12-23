package paths

import (
	"fmt"
	"strings"

	"golang.org/x/text/unicode/norm"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// variousArtistsID is MusicBrainz' artist for compilations.
const (
	variousArtistsID = "89ad4ac3-39f7-470e-963a-56509c546377"
	variousArtists   = "Various Artists"
)

// fields are the names a rule may use, spelled as in beets.
var fields = map[string]func(model.Tags) string{
	"album":         tag(model.TagAlbum),
	"albumartist":   tag(model.TagAlbumArtist),
	"albumdisambig": tag(model.TagAlbumComment),
	"albumtype":     tag(model.TagReleaseType), // the first, e.g. "album"
	"albumtypes":    all(model.TagReleaseType), // all, e.g. "album; soundtrack"
	"artist":        tag(model.TagArtist),
	"catalognum":    tag("CATALOGNUMBER"),
	"comp":          various, // "1" for various artists, else ""
	"composer":      tag("COMPOSER"),
	"country":       tag(model.TagReleaseCountry),
	"disc":          number(model.TagDisc),
	"disctitle":     tag(model.TagDiscSubtitle),
	"disctotal":     number("DISCTOTAL"),
	"genre":         tag(model.TagGenre),
	"label":         tag(model.TagLabel),
	"mb_albumid":    tag(model.TagReleaseID),
	"media":         tag("MEDIA"),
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
	return wrkit.Get(tags, "MUSICBRAINZ_ALBUMARTISTID") == variousArtistsID || wrkit.Get(tags, model.TagAlbumArtist) == variousArtists
}

func various(tags model.Tags) string {
	if Various(tags) {
		return "1"
	}
	return ""
}

// read takes all fields from the tags and makes them fit for a path: one
// Unicode form, no separators ("AC/DC" becomes "AC_DC").
func read(tags model.Tags) values {
	out := make(values, len(fields))
	for name, get := range fields {
		out[name] = strings.ReplaceAll(norm.NFC.String(get(tags)), "/", "_")
	}
	return out
}

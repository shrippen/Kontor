package checks

import (
	"slices"
	"strings"
	"unicode"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// Named is a release with the names of its artists as imports write them.
func Named(release model.Release, rules settings.ArtistLanguage) model.Release {
	return wrkit.NamedArtists(release, rules)
}

// ArtistNamings are the artists of a release that some rules rename.
func ArtistNamings(release model.Release) []model.ArtistNaming { return wrkit.ArtistNamings(release) }

// NamedBy is what these rules say of one of them.
func NamedBy(one model.ArtistNaming, rules settings.ArtistLanguage) model.ArtistChoice {
	return wrkit.NamedBy(one, rules)
}

// ArtistChoices is what the rules say of the artists of a release, by their
// MusicBrainz ID.
func ArtistChoices(release model.Release, rules settings.ArtistLanguage) map[string]model.ArtistChoice {
	return wrkit.ArtistChoices(release, rules)
}

// HoldOriginals keeps rows from being picked beforehand that would take a
// Latin name of an album back to another script, only because MusicBrainz has
// no English one: "Joe Hisaishi" → "久石譲". Credits say what the release does.
func HoldOriginals(fields []model.FieldDiff, release model.Release, rules settings.ArtistLanguage) {
	var foreign []string
	for _, name := range wrkit.Unnamed(release, rules) {
		if !latin(name) {
			foreign = append(foreign, name)
		}
	}
	for _, field := range fields {
		if strings.HasSuffix(field.Tag, "_CREDIT") {
			continue
		}
		for i, row := range field.Rows {
			field.Rows[i].Held = takesBack(field.Tag, row, foreign)
		}
	}
}

// takesBack says whether a row puts one of these names in the place of a Latin
// one. Each counts for itself: of "Joe Hisaishi & 麻衣" → "久石譲 & 麻衣" the
// first is new and something Latin is gone.
func takesBack(tag string, row model.DiffRow, foreign []string) bool {
	joined := tag == model.TagArtist || tag == model.TagAlbumArtist // several in one value
	has := func(values []string, name string) bool {
		return slices.ContainsFunc(values, func(value string) bool {
			return value == name || joined && strings.Contains(value, name)
		})
	}
	latinGone := slices.ContainsFunc(row.Is, func(value string) bool {
		return hasLatin(value) && !has(row.Now, value)
	})
	return latinGone && slices.ContainsFunc(foreign, func(name string) bool {
		return has(row.Now, name) && !has(row.Is, name)
	})
}

// hasLatin says whether a name has a Latin letter.
func hasLatin(name string) bool {
	return strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Latin, r) })
}

package checks

import (
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// Named is a release with the names of its artists as imports write them.
func Named(release model.Release, rules settings.ArtistLanguage) model.Release {
	return wrkit.NamedArtists(release, rules)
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

// takesBack says whether a row puts one of these names where Latin ones are.
// The shown artist joins several, e.g. "久石譲 & 麻衣".
func takesBack(tag string, row model.DiffRow, foreign []string) bool {
	if len(row.Is) == 0 || slices.ContainsFunc(row.Is, func(value string) bool { return !latin(value) }) {
		return false
	}
	joined := tag == model.TagArtist || tag == model.TagAlbumArtist
	return slices.ContainsFunc(row.Now, func(value string) bool {
		return slices.ContainsFunc(foreign, func(name string) bool {
			return value == name || joined && strings.Contains(value, name)
		})
	})
}

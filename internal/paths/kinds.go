package paths

import (
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// The release types of MusicBrainz that make a kind.
const (
	typeSoundtrack = "soundtrack"
	typeSingle     = "single"
	typeEP         = "ep"
)

// KindOf sorts an album by the tags of one of its tracks. It has one kind: a
// soundtrack by many artists is a soundtrack.
func KindOf(tags model.Tags) model.ExampleKind {
	// Some programs write all types as one value: "album; soundtrack".
	types := strings.FieldsFunc(strings.ToLower(strings.Join(wrkit.Values(tags, model.TagReleaseType), ";")), func(c rune) bool {
		return c == ';' || c == '/' || c == ',' || c == ' '
	})
	typed := func(want string) bool { return slices.Contains(types, want) }
	switch {
	case typed(typeSoundtrack):
		return model.ExampleSoundtrack
	case Various(tags):
		return model.ExampleSampler
	case wrkit.Number(tags, model.TagDiscTotal) > 1:
		return model.ExampleDiscs
	case typed(typeSingle) || typed(typeEP):
		return model.ExampleSingle
	}
	return model.ExampleAlbum
}

// inventedBook are the tags of a made-up audiobook, alone or in a series.
func inventedBook(kind model.ExampleKind) model.Tags {
	tags := model.Tags{
		model.TagArtist: {"Nele Deich"}, model.TagAlbum: {"Die Flut"}, model.TagTitle: {"Kapitel 1"}, model.TagDate: {"2019"},
		model.TagComposer: {"Jan Priel"}, model.TagSubtitle: {"Ein Küstenkrimi"}, model.TagLanguage: {"deutsch"},
		model.TagPublisher: {"Deich"}, model.TagASIN: {"B000000000"},
	}
	if kind == model.ExampleSeries {
		tags[model.TagSeries] = []string{"Küstenkrimi"}
		tags[model.TagSeriesPart] = []string{"2"}
	}
	return tags
}

// Invented are the tags of a made-up track of a kind, to show rules on where
// the library has no such album.
func Invented(kind model.ExampleKind) model.Tags {
	if kind == model.ExampleBook || kind == model.ExampleSeries {
		return inventedBook(kind)
	}
	tags := model.Tags{
		model.TagAlbum: {"Salzwiesen"}, model.TagAlbumArtist: {"Nordlicht"}, model.TagArtist: {"Nordlicht"},
		model.TagTitle: {"Ebbe"}, model.TagDate: {"2001"}, model.TagTrack: {"1"}, model.TagReleaseType: {"album"},
		model.TagOriginalDate: {"2001"}, model.TagTrackTotal: {"10"}, model.TagLabel: {"Deich"}, model.TagGenre: {"Folk"},
		model.TagDisc: {"1"}, model.TagDiscTotal: {"1"}, model.TagMedia: {"CD"}, model.TagReleaseCountry: {"DE"},
	}
	switch kind {
	case model.ExampleSingle:
		tags[model.TagAlbum] = []string{"Ebbe"}
		tags[model.TagReleaseType] = []string{typeSingle}
	case model.ExampleDiscs:
		tags[model.TagDiscTotal] = []string{"2"}
	case model.ExampleSampler:
		tags[model.TagAlbum] = []string{"Küstenfunk"}
		tags[model.TagAlbumArtist] = []string{model.VariousArtists}
		tags[model.TagReleaseType] = []string{"album", "compilation"}
	case model.ExampleSoundtrack:
		tags[model.TagAlbum] = []string{"Der Leuchtturm"}
		tags[model.TagReleaseType] = []string{"album", typeSoundtrack}
	}
	return tags
}

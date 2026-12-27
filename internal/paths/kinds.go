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
	types := wrkit.Values(tags, model.TagReleaseType)
	typed := func(want string) bool {
		return slices.ContainsFunc(types, func(t string) bool { return strings.EqualFold(t, want) })
	}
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

// Invented are the tags of a made-up track of a kind, to show rules on where
// the library has no such album.
func Invented(kind model.ExampleKind) model.Tags {
	tags := model.Tags{
		model.TagAlbum: {"Salzwiesen"}, model.TagAlbumArtist: {"Nordlicht"}, model.TagArtist: {"Nordlicht"},
		model.TagTitle: {"Ebbe"}, model.TagDate: {"2001"}, model.TagTrack: {"1"}, model.TagReleaseType: {"album"},
	}
	switch kind {
	case model.ExampleSingle:
		tags[model.TagAlbum] = []string{"Ebbe"}
		tags[model.TagReleaseType] = []string{typeSingle}
	case model.ExampleDiscs:
		tags[model.TagDisc], tags[model.TagDiscTotal] = []string{"1"}, []string{"2"}
	case model.ExampleSampler:
		tags[model.TagAlbum] = []string{"Küstenfunk"}
		tags[model.TagAlbumArtist] = []string{variousArtists}
		tags[model.TagReleaseType] = []string{"album", "compilation"}
	case model.ExampleSoundtrack:
		tags[model.TagAlbum] = []string{"Der Leuchtturm"}
		tags[model.TagReleaseType] = []string{"album", typeSoundtrack}
	}
	return tags
}

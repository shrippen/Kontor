package match

import (
	"slices"
	"testing"

	"kontor/internal/model"
)

func tagged(pairs ...string) model.Track {
	tags := model.Tags{}
	for i := 0; i < len(pairs); i += 2 {
		tags[pairs[i]] = []string{pairs[i+1]}
	}
	return model.Track{Tags: tags}
}

func TestAlbums(t *testing.T) {
	album, artist, release := model.TagAlbum, model.TagAlbumArtist, model.TagReleaseID
	for _, c := range []struct {
		name   string
		tracks []model.Track
		want   []model.Group
	}{
		{"one album", []model.Track{tagged(album, "Fog", artist, "Ann"), tagged(album, "Fog", artist, "Ann")},
			[]model.Group{{Name: "Fog", Tracks: 2}}},
		{"two albums", []model.Track{tagged(album, "Fog"), tagged(album, "Sea"), tagged(album, "Sea")},
			[]model.Group{{Name: "Fog", Tracks: 1}, {Name: "Sea", Tracks: 2}}},
		{"empty tags count for nothing", []model.Track{tagged(album, "Fog"), tagged(), tagged(album, ""), tagged(album, "fog")},
			[]model.Group{{Name: "Fog", Tracks: 2}}},
		{"no tags", []model.Track{tagged(), tagged()}, []model.Group{}},
		{"same name, other album artist", []model.Track{tagged(album, "Hits", artist, "Ann"), tagged(album, "Hits", artist, "Bo")},
			[]model.Group{{Name: "Hits – Ann", Tracks: 1}, {Name: "Hits – Bo", Tracks: 1}}},
		{"sampler", []model.Track{tagged(album, "Mix", artist, "Various", model.TagArtist, "Ann"), tagged(album, "Mix", artist, "Various", model.TagArtist, "Bo")},
			[]model.Group{{Name: "Mix", Tracks: 2}}},
		{"discs", []model.Track{tagged(album, "Fog", model.TagDisc, "1"), tagged(album, "Fog", model.TagDisc, "2")},
			[]model.Group{{Name: "Fog", Tracks: 2}}},
		{"other release, same name", []model.Track{tagged(album, "Fog", release, "a"), tagged(album, "Fog", release, "b")},
			[]model.Group{{Name: "Fog", Tracks: 1}, {Name: "Fog", Tracks: 1}}},
		{"release without album joins its album", []model.Track{tagged(album, "Fog", release, "a"), tagged(release, "a")},
			[]model.Group{{Name: "Fog", Tracks: 2}}},
	} {
		if got := Albums(c.tracks); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

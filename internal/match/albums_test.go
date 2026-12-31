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

// albumsOf are the albums of members alone.
func albumsOf(tracks []model.Track) []model.Group {
	groups, _ := members(tracks)
	return groups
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
		{"album artist does not tell apart", []model.Track{tagged(album, "Hits", artist, "Ann"), tagged(album, "Hits", artist, "Bo")},
			[]model.Group{{Name: "Hits", Tracks: 2}}},
		{"bonus track of another album artist", []model.Track{tagged(album, "X", artist, "Ann"), tagged(album, "X", artist, "Ann"), tagged(album, "X", artist, "Ann feat. Bo")},
			[]model.Group{{Name: "X", Tracks: 3}}},
		{"sampler", []model.Track{tagged(album, "Mix", artist, "Various", model.TagArtist, "Ann"), tagged(album, "Mix", artist, "Various", model.TagArtist, "Bo")},
			[]model.Group{{Name: "Mix", Tracks: 2}}},
		{"discs", []model.Track{tagged(album, "Fog", model.TagDisc, "1"), tagged(album, "Fog", model.TagDisc, "2")},
			[]model.Group{{Name: "Fog", Tracks: 2}}},
		{"disc marks", []model.Track{tagged(album, "X (Disc 1)"), tagged(album, "X [CD 2]"), tagged(album, "X - Disc 3"), tagged(album, "x CD4"), tagged(album, "X Disc One"), tagged(album, "X")},
			[]model.Group{{Name: "X", Tracks: 6}}},
		{"disc marks with the same release", []model.Track{tagged(album, "X (Disc 1)", release, "r"), tagged(album, "X (Disc 2)", release, "r")},
			[]model.Group{{Name: "X", Tracks: 2}}},
		{"disc marks, long forms", []model.Track{tagged(album, "X (Disc 1 of 2)"), tagged(album, "X (Disc 2: Late)"), tagged(album, "X (Disc 3 - Early)"), tagged(album, "X (CD IV)"),
			tagged(album, "X (Bonus Disc)"), tagged(album, "X (Disc 1) [Remastered]"), tagged(album, "X Disc Seven")},
			[]model.Group{{Name: "X", Tracks: 7}}},
		{"names that only look like a disc mark", []model.Track{tagged(album, "Trance Disc 2003"), tagged(album, "Trance Disc 2004"), tagged(album, "X Discone"), tagged(album, "Compact Disc"), tagged(album, "Disco"), tagged(album, "Love CD")},
			[]model.Group{{Name: "Trance Disc 2003", Tracks: 1}, {Name: "Trance Disc 2004", Tracks: 1}, {Name: "X Discone", Tracks: 1}, {Name: "Compact Disc", Tracks: 1}, {Name: "Disco", Tracks: 1}, {Name: "Love CD", Tracks: 1}}},
		{"same name, different releases", []model.Track{tagged(album, "Hits", release, "aaaaaaaa-1"), tagged(album, "Hits", release, "bbbbbbbb-2")},
			[]model.Group{{Name: "Hits (aaaaaaaa)", Tracks: 1}, {Name: "Hits (bbbbbbbb)", Tracks: 1}}},
		{"same name in other case, different releases", []model.Track{tagged(album, "Greatest Hits", release, "aaaaaaaa-1"), tagged(album, "Greatest hits", release, "bbbbbbbb-2")},
			[]model.Group{{Name: "Greatest Hits (aaaaaaaa)", Tracks: 1}, {Name: "Greatest hits (bbbbbbbb)", Tracks: 1}}},
		{"disc marks, more forms", []model.Track{tagged(album, "X (CD 1/2)"), tagged(album, "X (Disc 2/2)"), tagged(album, "X Disc.2"), tagged(album, "X (Disc.3)"), tagged(album, "X (Disc A)"), tagged(album, "X (disc d)"),
			tagged(album, "X, Disc 1"), tagged(album, "X — Disc 2"), tagged(album, "X – Disc 2"), tagged(album, "X")},
			[]model.Group{{Name: "X", Tracks: 10}}},
		{"more names that only look like a disc mark", []model.Track{tagged(album, "Pure Disco 2"), tagged(album, "Trance Disc 2003"), tagged(album, "X (Disc E)"), tagged(album, "X (Disc AB)"), tagged(album, "X")},
			[]model.Group{{Name: "Pure Disco 2", Tracks: 1}, {Name: "Trance Disc 2003", Tracks: 1}, {Name: "X (Disc E)", Tracks: 1}, {Name: "X (Disc AB)", Tracks: 1}, {Name: "X", Tracks: 1}}},
		{"same name, one release", []model.Track{tagged(album, "Hits", release, "a"), tagged(album, "Hits")},
			[]model.Group{{Name: "Hits", Tracks: 2}}},
		{"inner spaces", []model.Track{tagged(album, "X  Y"), tagged(album, "X Y")},
			[]model.Group{{Name: "X Y", Tracks: 2}}},
		{"other release, other name", []model.Track{tagged(album, "Fog", release, "a"), tagged(album, "Sea", release, "b")},
			[]model.Group{{Name: "Fog", Tracks: 1}, {Name: "Sea", Tracks: 1}}},
		{"release without album joins its album", []model.Track{tagged(album, "Fog", release, "a"), tagged(release, "a")},
			[]model.Group{{Name: "Fog", Tracks: 2}}},
		{"a name that is only a disc mark stays", []model.Track{tagged(album, "CD 1"), tagged(album, "Sea")},
			[]model.Group{{Name: "CD 1", Tracks: 1}, {Name: "Sea", Tracks: 1}}},
	} {
		if got := albumsOf(c.tracks); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The tracks in any order give the same albums, with the same numbers.
func TestAlbumsOrder(t *testing.T) {
	tracks := []model.Track{
		tagged(model.TagReleaseID, "r1"),
		tagged(model.TagAlbum, "X"),
		tagged(model.TagAlbum, "Y", model.TagReleaseID, "r1"),
		tagged(model.TagAlbum, "X", model.TagReleaseID, "r2"),
	}
	sizes := func(groups []model.Group) []int {
		var out []int
		for _, g := range groups {
			out = append(out, g.Tracks)
		}
		slices.Sort(out)
		return out
	}
	want := []int{2, 2} // {r1, Y+r1} and {X, X+r2}
	for _, perm := range permutations(len(tracks)) {
		ordered := make([]model.Track, len(tracks))
		for i, p := range perm {
			ordered[i] = tracks[p]
		}
		if got := sizes(albumsOf(ordered)); !slices.Equal(got, want) {
			t.Errorf("order %v: %v, want %v", perm, got, want)
		}
	}
}

// A name shared by two releases joins nothing without a release: the
// result is the same in every order.
func TestAlbumsOrderReleases(t *testing.T) {
	tracks := []model.Track{
		tagged(model.TagAlbum, "X (Disc 1)", model.TagReleaseID, "r1"),
		tagged(model.TagAlbum, "X (Disc 2)"),
		tagged(model.TagAlbum, "X (Disc 3)", model.TagReleaseID, "r2"),
		tagged(model.TagAlbum, "X"),
	}
	want := []int{1, 1, 2}
	for _, perm := range permutations(len(tracks)) {
		ordered := make([]model.Track, len(tracks))
		for i, p := range perm {
			ordered[i] = tracks[p]
		}
		var got []int
		for _, g := range albumsOf(ordered) {
			got = append(got, g.Tracks)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("order %v: %v, want %v", perm, got, want)
		}
	}
}

func permutations(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, p := range permutations(n - 1) {
		for at := range n {
			q := slices.Insert(slices.Clone(p), at, n-1)
			out = append(out, q)
		}
	}
	return out
}

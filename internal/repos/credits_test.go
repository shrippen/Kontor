package repos_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The first track by disc and number counts, and two artists are none.
func TestCredits(t *testing.T) {
	d := testkit.Database(t)

	track := func(name string, disc, number int, artists ...string) model.TrackRow {
		return model.TrackRow{Name: name, Disc: disc, Number: number, Tags: model.Tags{
			model.TagAlbumArtistID: artists, model.TagReleaseGroupID: {"fog"}}}
	}
	albums := repos.NewAlbums(d)
	put := func(tracks ...model.TrackRow) model.Credit {
		t.Helper()
		if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "One", Artist: "Ann"}, Tracks: tracks}}); err != nil {
			t.Fatal(err)
		}
		got, err := albums.Credits()
		if err != nil || len(got) != 1 {
			t.Fatal(got, err)
		}
		return got[0]
	}

	if got, want := put(track("c", 2, 1, "cy"), track("b", 1, 2, "bo"), track("a", 1, 1, "ann")), (model.Credit{Folder: "One", Artist: "Ann", ArtistID: "ann", GroupID: "fog"}); got != want {
		t.Errorf("%+v", got)
	}
	if got := put(track("a", 1, 1, "ann", "bo")); got.ArtistID != "" || got.GroupID != "fog" {
		t.Errorf("two artists: %+v", got)
	}
	if got := put(); got.ArtistID != "" || got.GroupID != "" {
		t.Errorf("no track: %+v", got)
	}
}

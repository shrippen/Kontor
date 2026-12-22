package repos_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// OfRelease finds the albums of a release, none for no release.
func TestOfRelease(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	albums := repos.NewAlbums(d)
	err = albums.Put([]model.Entry{
		{Album: model.Album{Folder: "B/Two", ReleaseID: "rel-1"}},
		{Album: model.Album{Folder: "A/One", ReleaseID: "rel-1"}},
		{Album: model.Album{Folder: "C/Three", ReleaseID: "rel-2"}},
		{Album: model.Album{Folder: "D/Four"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for release, want := range map[string][]string{"rel-1": {"A/One", "B/Two"}, "rel-2": {"C/Three"}, "rel-3": nil, "": nil} {
		got, err := albums.OfRelease(release)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("release %q: %v %v, want %v", release, got, err, want)
		}
	}
}

// A stored search keeps the sound of its folder and the folder it ran into.
func TestMatchesSound(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	matches := repos.NewMatches(d)
	want := model.Found{Folder: "auto/A", Existing: "A/One", Sound: model.Sound{Tracks: 9, Expected: 10, Codec: "flac", SampleRate: 96000, BitDepth: 24, Length: time.Hour}}
	if err := matches.Set(want); err != nil {
		t.Fatal(err)
	}
	found, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	if got := found["auto/A"]; got.Sound != want.Sound || got.Existing != want.Existing {
		t.Errorf("got %+v %q, want %+v %q", got.Sound, got.Existing, want.Sound, want.Existing)
	}
}

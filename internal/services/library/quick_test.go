package library_test

import (
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Enter opens the first hit: an album whose title begins with the text stands
// before one of an artist that does, and that before one that only holds it.
func TestQuickAlbumOrder(t *testing.T) {
	d := testkit.Database(t)
	var entries []model.Entry
	for _, a := range [][2]string{{"Ann", "Northern Harbour"}, {"Harbour Choir", "Winter Songs"}, {"The Lanterns", "Harbour Lights"}} {
		entries = append(entries, model.Entry{Album: model.Album{Folder: a[0] + "/" + a[1], Artist: a[0], Title: a[1], Tracks: 1}})
	}
	albums := repos.NewAlbums(d)
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, nil)

	for count, want := range map[int][]string{3: {"Harbour Lights", "Winter Songs", "Northern Harbour"}, 1: {"Harbour Lights"}} {
		hits, err := lib.Quick("harbour", count)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range hits.Albums {
			got = append(got, c.Title)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%d: %q, want %q", count, got, want)
		}
	}
}

// An album named just as typed is not lost behind those that begin with it.
func TestQuickExactFirst(t *testing.T) {
	d := testkit.Database(t)
	var entries []model.Entry
	for _, a := range [][2]string{{"Ann", "Live at A"}, {"Ann", "Live at B"}, {"Ann", "Live at C"}, {"Ann", "Live at D"}, {"Ann", "Live at E"}, {"Ann", "Live at F"}, {"Zoe", "Live"}} {
		entries = append(entries, model.Entry{Album: model.Album{Folder: a[0] + "/" + a[1], Artist: a[0], Title: a[1], Tracks: 1}})
	}
	albums := repos.NewAlbums(d)
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}

	hits, err := library.New(albums, repos.NewMark(d), nil, nil).Quick("live", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Albums) != 5 || hits.Albums[0].Title != "Live" {
		t.Errorf("%d albums, the first %q", len(hits.Albums), hits.Albums[0].Title)
	}
}

package repos_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// Names need not be UTF-8: what is asked for many folders at once finds such a
// folder all the same.
func TestListsOddName(t *testing.T) {
	const folder = "Ann/Caf\xe9"
	d := testkit.Database(t)
	albums, books := repos.NewAlbums(d), repos.NewBooks(d, "Books")
	entry := model.Entry{Album: model.Album{Folder: folder, Title: "A"}, Cover: &model.Cover{Color: "red"},
		Tracks: []model.TrackRow{{Name: "1.flac"}}}
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	if err := books.Put(model.BookEntry{Folder: folder, Color: "red"}); err != nil {
		t.Fatal(err)
	}
	asked := []string{folder}

	if colors, err := albums.Colors(asked); err != nil || colors[folder] != "red" {
		t.Errorf("colors: %q %v", colors, err)
	}
	if faces, err := albums.Faces(asked); err != nil || faces[folder].Title != "A" {
		t.Errorf("faces: %v %v", faces, err)
	}
	if faces, err := books.Faces(asked); err != nil || faces[folder].Color != "red" {
		t.Errorf("faces of books: %v %v", faces, err)
	}
	if sounds, err := albums.Sounds(asked); err != nil || len(sounds) != 1 {
		t.Errorf("sounds: %v %v", sounds, err)
	}
	var tracks []string
	err := albums.Tagged(asked, func(_ string, track model.TrackRow) { tracks = append(tracks, track.Name) })
	if err != nil || len(tracks) != 1 {
		t.Errorf("tagged: %q %v", tracks, err)
	}
}

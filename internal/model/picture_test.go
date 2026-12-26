package model_test

import (
	"testing"

	"kontor/internal/model"
)

func TestPictureNames(t *testing.T) {
	for name, want := range map[string]int{"cover.jpg": 0, "Folder.JPG": 1, "front.png": 2, "back.jpg": -1, "cover.txt": -1, "disc1.jpg": -1} {
		if got := model.CoverRank(name); got != want {
			t.Errorf("%s: rank %d, want %d", name, got, want)
		}
	}
	for name, want := range map[string]int{"disc1.jpg": 1, "CD2.png": 2, "disc12.webp": 12, "disc.jpg": 0, "discography.jpg": -1, "disc1.txt": -1} {
		if got, ok := model.DiscPicture(name); got != max(want, 0) || ok != (want >= 0) {
			t.Errorf("%s: disc %d %t, want %d", name, got, ok, want)
		}
	}
	for name, want := range map[string]bool{"artist.jpg": true, "Artist.PNG": true, "artists.jpg": false, "artist.txt": false} {
		if got := model.IsArtistPicture(name); got != want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

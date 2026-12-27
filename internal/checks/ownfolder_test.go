package checks_test

import (
	"strings"
	"testing"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// Only a folder surely named after the album is its own; one that may be the
// artist's is not, however either is written.
func TestOwnFolder(t *testing.T) {
	for _, c := range []struct {
		folder, album, artist string
		want                  bool
	}{
		{"Ann/Sea", "Sea", "Ann", true},
		{"Ann/[1999] Sea (Deluxe)", "Sea", "Ann", true},
		{"Ann/Ann - Sea", "Sea", "Ann", true},
		{"Ann/Sea", "Sea [Disc 1]", "Ann", true},
		{"Taylor Swift/1989", "1989", "Taylor Swift", true},
		{"Sea", "Sea", "Ann", false},
		{"Rock/The Beatles", "The Beatles", "Beatles, The", false},
		{"Rock/Beatles", "Beatles", "The Beatles", false},
		{"Rock/Ann", "Ann", "Ann feat. Bo", false},
		{"Rock/Ann & Bo", "Ann & Bo", "Ann; Bo", false},
		{"Rock/The Ann", "Ann", "Ann", false},
		{"Pop/Max & Ed", "X", "Ed", false},
		{"Rock/Beatles 1960-1970", "1", "Beatles", false},
		{"Rock/Ann", "+", "Bo", false},
	} {
		entry := model.Entry{Tracks: []model.TrackRow{{Tags: model.Tags{model.TagAlbum: {c.album}, model.TagArtist: strings.Split(c.artist, "; ")}}}}
		if got := checks.OwnFolder(c.folder, []model.Entry{entry}); got != c.want {
			t.Errorf("%s of %q by %q: %v", c.folder, c.album, c.artist, got)
		}
	}
}

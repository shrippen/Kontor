package repos

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A name need not be UTF-8; its mark follows too.
func TestMarkOddName(t *testing.T) {
	d := testkit.Database(t)
	albums, lyrics := NewAlbums(d), NewLyrics(d)
	put := func(folder, name string) {
		t.Helper()
		entry := model.Entry{Album: model.Album{Folder: folder}, Tracks: []model.TrackRow{{Name: name, Size: 9, Changed: time.Unix(5, 6)}}}
		if err := albums.Put([]model.Entry{entry}); err != nil {
			t.Fatal(err)
		}
	}
	put("A/\xe9", "1\xe9.flac")
	if err := lyrics.SetMarks("A/\xe9", []string{"1\xe9.flac"}, model.Instrumental); err != nil {
		t.Fatal(err)
	}
	put("B/\xe8", "2\xe8.flac")

	if marks, err := lyrics.Marks("B/\xe8"); err != nil || !marks["2\xe8.flac"] {
		t.Errorf("%v %v", marks, err)
	}
}

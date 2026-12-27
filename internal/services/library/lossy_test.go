package library_test

import (
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The albums with lossy tracks are listed, the worst first, until the owner
// keeps one (Z-12).
func TestLossy(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	put := func(folder string, tracks ...model.Audio) {
		e := model.Entry{Album: model.Album{Folder: folder}}
		for i, audio := range tracks {
			e.Tracks = append(e.Tracks, model.TrackRow{Name: string(rune('a' + i)), Track: model.Track{Audio: audio}})
		}
		if err := albums.Put([]model.Entry{e}); err != nil {
			t.Fatal(err)
		}
	}
	mp3 := func(rate int) model.Audio { return model.Audio{Codec: "mpeg", Bitrate: rate} }
	flac := model.Audio{Codec: "flac", Bitrate: 900}
	put("Good", mp3(320), mp3(320))
	put("Bad", mp3(128), flac)
	put("Unknown", mp3(0))
	put("Lossless", flac)
	s := library.New(albums, repos.NewMark(d), testkit.Folders(t), nil)

	listed := func() (folders []string, hidden int) {
		rows, hidden, err := s.Lossy()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			folders = append(folders, r.Card.Folder)
		}
		return folders, hidden
	}
	if got, _ := listed(); !slices.Equal(got, []string{"Bad", "Good", "Unknown"}) {
		t.Errorf("listed %v", got)
	}
	if err := s.HideLossy("Bad"); err != nil {
		t.Fatal(err)
	}
	if got, hidden := listed(); hidden != 1 || !slices.Equal(got, []string{"Good", "Unknown"}) {
		t.Errorf("listed %v, %d hidden", got, hidden)
	}
	if err := s.ShowLossy(); err != nil {
		t.Fatal(err)
	}
	if got, hidden := listed(); hidden != 0 || len(got) != 3 {
		t.Errorf("listed %v, %d hidden", got, hidden)
	}
}

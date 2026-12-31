package library_test

import (
	"fmt"
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// Two names of one tag are one rule and one row, an album with both counts
// once.
func TestTryTagsOtherName(t *testing.T) {
	w := newWorld(t)
	entry := model.Entry{Album: model.Album{Folder: "a", Title: "Fog"},
		Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: model.Tags{"DATE": {"1999"}, "YEAR": {"1999"}}}}}}
	if err := w.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	w.library.UseTags(settings.Tags{Keep: []string{"DATE"}})

	effects, err := w.library.TryTags("keep: [year]")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprint(effects), "[{DATE keep keep 1 1999 Fog}]"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The tags are read once, and again after something was written: what is tried
// in between asks for the same.
func TestTryTagsKept(t *testing.T) {
	w := newWorld(t)
	put := func(folder string) {
		t.Helper()
		entry := model.Entry{Album: model.Album{Folder: folder}, Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: model.Tags{"GENRE": {"Pop"}}}}}}
		if err := w.albums.Put([]model.Entry{entry}); err != nil {
			t.Fatal(err)
		}
	}
	beat := int64(1)
	w.library.UseBeat(func() (int64, error) { return beat, nil })
	carry := func(want int) {
		t.Helper()
		if found, err := w.library.TryTags("keep: [genre]"); err != nil || len(found) != 1 || found[0].Albums != want {
			t.Errorf("%+v, %v, want %d albums", found, err, want)
		}
	}

	put("Ann/Fog")
	carry(1)
	put("Ann/Sea") // unnoticed, as the beat is the same
	carry(1)
	beat++
	carry(2)
}

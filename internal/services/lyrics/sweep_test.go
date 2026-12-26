package lyrics_test

import (
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/lyrics"
)

// A single search does not wait behind the search of many albums (L-07).
func TestSearchBesideMany(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "a", "two": "b"}
	w.songs.hold, w.songs.held, w.songs.freed = "one", make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(w.songs.freed) })

	if err := w.words.AskSearchMany([]string{album}); err != nil {
		t.Fatal(err)
	}
	<-w.songs.held

	page := w.search("two.flac")
	if page.Rows[1].Found == nil {
		t.Errorf("nothing found: %+v", page.Rows)
	}
}

// The sure texts of an album are written without ticking them, the unsure ones
// stay; a track that got its file in the meantime is left alone (L-07).
func TestWriteSure(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "a", "two": "b", "three": "c"}
	w.songs.unsure["two"] = true
	w.search("")
	w.put("three.txt", "mine")
	w.scan()

	if err := w.albums.Pick([]string{album}); err != nil {
		t.Fatal(err)
	}
	many, err := w.words.Many()
	if err != nil || len(many.Found) != 1 || many.Found[0].Sure != 1 {
		t.Fatalf("%+v %v", many, err)
	}
	stamp := many.Found[0].Stamp
	if err := w.words.WriteSure(album, stamp, 0); err != nil {
		t.Fatal(err)
	}
	if got := w.files(); len(got) != 2 || got["one.lrc"] != "a" || got["three.txt"] != "mine" {
		t.Errorf("written: %v", got)
	}
	if err := w.words.WriteSure(album, stamp, 0); !errors.Is(err, lyrics.ErrStale) {
		t.Errorf("a second time: %v", err)
	}
}

// The search of many says at its end how many albums it asked about and which
// sources did not answer.
func TestSearchManySums(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.down = []model.LyricSource{model.SourceLRCLIB}
	if err := w.words.AskSearchMany([]string{album}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); w.sweeps.Busy("lyrics.search.many", ""); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it does not end")
		}
	}

	many, err := w.words.Many()
	if err != nil || many.Searched != 1 || many.Missed != "lrclib" {
		t.Errorf("%d searched, missed %q, %v", many.Searched, many.Missed, err)
	}
}

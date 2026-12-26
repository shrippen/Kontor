package lyrics_test

import (
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/services/lyrics"
	"kontor/internal/testkit"
)

// A search that ends while the page is read is not lost: the page shows what
// it found, or says that it still runs.
func TestSearchEndsWhileRead(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "a"}
	w.songs.hold, w.songs.held, w.songs.freed = "one", make(chan struct{}), make(chan struct{})

	if err := w.words.AskSearch(album, ""); err != nil {
		t.Fatal(err)
	}
	<-w.songs.held

	// The search goes on and ends right after the page has read what was found.
	read := testkit.Between(t, w.db, "FROM lyric_finds", func() {
		close(w.songs.freed)
		for end := time.Now().Add(time.Minute); w.queue.Busy("lyrics.search", album); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Error("it does not end")
				return
			}
		}
	})
	reader := lyrics.New(lyrics.Parts{Albums: w.albums, Store: repos.NewLyrics(read), Changes: w.changes, Folders: w.folders,
		Queue: w.queue, Sweeps: w.sweeps, Mode: lyrics.Writable})

	page, err := reader.Album(album)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Waiting && page.Rows[0].Found == nil {
		t.Errorf("neither waiting nor found: %+v", page.Rows[0])
	}
}

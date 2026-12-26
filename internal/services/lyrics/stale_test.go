package lyrics_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/lyrics"
	"kontor/internal/testkit"
)

// retag gives a track of the album another title, as an owner who corrects
// swapped tags.
func (w *world) retag(name, title string) {
	w.t.Helper()
	testkit.Audio(w.t, w.path(album+"/"+name), model.Tags{"ALBUM": {"Sea"}, "ALBUMARTIST": {"Ann"},
		"ARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {"1"}})
}

// A find is for the title it was searched for: with another one behind the
// file it is neither offered nor written.
func TestFindOfAnotherTitle(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "words of one"}
	old := w.search("one.flac")

	w.retag("one.flac", "nine")
	w.scan()
	page, err := w.words.Album(album)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range page.Rows {
		if row.Found != nil {
			t.Errorf("offered for %q: %q", row.Track.Title, row.Found.Lyric.Text)
		}
	}
	if err := w.words.AskWrite(album, yes(old, "one.flac")); err != nil {
		t.Fatal(err)
	}
	if page = w.done(); !errors.Is(page.Failed, lyrics.ErrStale) || len(w.files()) != 0 {
		t.Errorf("written: %v, %v", w.files(), page.Failed)
	}
}

// The files are looked at, not the catalogue: retagged and not scanned yet.
func TestFindRetagged(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "words of one"}
	page := w.search("one.flac")

	w.retag("one.flac", "nine")
	if err := w.words.AskWrite(album, yes(page, "one.flac")); err != nil {
		t.Fatal(err)
	}
	if page = w.done(); !errors.Is(page.Failed, lyrics.ErrStale) || len(w.files()) != 0 {
		t.Errorf("written: %v, %v", w.files(), page.Failed)
	}
}

// A file that changes while the write waits for the lock is not written
// beside.
func TestFindRetaggedUnderLock(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "words of one"}
	page := w.search("one.flac")

	err := w.changes.Alone(func() error {
		if err := w.words.AskWrite(album, yes(page, "one.flac")); err != nil {
			return err
		}
		// The write has planned and waits for the lock now.
		for range 1000 {
			list, err := w.changes.List(1)
			if err != nil || len(list) == 1 {
				w.retag("one.flac", "nine")
				return err
			}
			time.Sleep(5 * time.Millisecond)
		}
		return errors.New("nothing was planned")
	})
	if err != nil {
		t.Fatal(err)
	}
	if page = w.done(); !errors.Is(page.Failed, lyrics.ErrStale) || len(w.files()) != 0 {
		t.Errorf("written: %v, %v", w.files(), page.Failed)
	}

	// The refused change is gone: "kontor apply" cannot write it either.
	if list, err := w.changes.List(1); err != nil || len(list) != 0 {
		t.Errorf("still listed: %+v %v", list, err)
	}
}

// A track marked while the search asked about it keeps no find.
func TestMarkDuringSearch(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts = map[string]string{"one": "a"}
	w.songs.hold, w.songs.held, w.songs.freed = "one", make(chan struct{}), make(chan struct{})
	if err := w.words.AskSearch(album, "one.flac"); err != nil {
		t.Fatal(err)
	}
	<-w.songs.held
	if err := w.words.Mark(album, "one.flac", model.Instrumental); err != nil {
		t.Fatal(err)
	}
	close(w.songs.freed)
	w.done()

	// Nothing was kept that would be there once the mark is taken back.
	if err := w.words.Mark(album, "one.flac", model.Sung); err != nil {
		t.Fatal(err)
	}
	page, err := w.words.Album(album)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range page.Rows {
		if row.Found != nil {
			t.Errorf("kept: %q", row.Found.Lyric.Text)
		}
	}
}

// A .txt is only hidden by lyrics with words in them: beside an empty or
// foreign file it is the only text and stays.
func TestConvertEmptyBeside(t *testing.T) {
	sides := map[string]string{
		"one.txt": "all my words", "one.lrc": "",
		"two.txt": "more words", "two.yaml": "foo: 1\n",
		"three.txt": "spare", "three.lrc": "[00:01.00]timed",
	}
	w := newWorld(t, sides)
	plains, err := w.words.Plains(0)
	if err != nil || len(plains.Albums) != 1 {
		t.Fatalf("%+v %v", plains, err)
	}
	if err := w.words.Convert(album, plains.Albums[0].Stamp, 0); err != nil {
		t.Fatal(err)
	}
	w.done()
	delete(sides, "three.txt")
	if !maps.Equal(w.files(), sides) {
		t.Errorf("%q", w.files())
	}
}

// stops notes whether the service had enough after a text.
type stops struct {
	text   string
	enough *bool
}

func (s stops) Each(_ context.Context, q model.LyricQuery, see func(model.Lyric) bool) error {
	*s.enough = see(model.Lyric{Source: model.SourceLRCLIB, Text: s.text, Album: q.Album, Length: q.Length})
	return nil
}

func (stops) Down() []model.LyricSource { return nil }

// Nothing beats a sure text, with times or without: no other source is asked.
func TestSureEndsSearch(t *testing.T) {
	w := newWorld(t, nil)
	enough := false
	w.words = w.asking(stops{"plain words", &enough})
	w.search("one.flac")
	if !enough {
		t.Error("the other sources are asked for nothing")
	}
}

// "Instrumental" alone is no words: the .txt beside it stays.
func TestConvertInstrumentalBeside(t *testing.T) {
	sides := map[string]string{"one.txt": "real words", "one.lrc": "[00:00.00]Instrumental\n"}
	w := newWorld(t, sides)
	plains, err := w.words.Plains(0)
	if err != nil || len(plains.Albums) != 1 || len(plains.Albums[0].Kept) != 1 {
		t.Fatalf("%+v %v", plains, err)
	}
	if err := w.words.Convert(album, plains.Albums[0].Stamp, 0); err != nil {
		t.Fatal(err)
	}
	w.done()
	if !maps.Equal(w.files(), sides) {
		t.Errorf("%q", w.files())
	}
}

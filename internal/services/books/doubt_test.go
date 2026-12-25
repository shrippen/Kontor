package books

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/audnexus"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

const second = "auto/Audiobooks/Sea"

// A book whose files do not all name the very same title and authors is not named by the
// first of them; nor is one after a disc or a part. A copy is known with and without that.
func TestAutoTitles(t *testing.T) {
	for name, c := range map[string]struct {
		one, two model.Tags
		shelf    string
		held     model.BookHeld
	}{
		"two discs":        {one: with("ALBUM", "Fog (CD 1)"), two: with("ALBUM", "Fog (CD 2)"), held: model.HeldTags},
		"one disc for all": {one: with("ALBUM", "Fog (CD 1)"), two: with("ALBUM", "Fog (CD 1)"), held: model.HeldTags},
		"a part for all":   {one: with("ALBUM", "Fog, Teil 2"), two: with("ALBUM", "Fog, Teil 2"), held: model.HeldTags},
		"a disc in words":  {one: with("ALBUM", "Fog (Disc One)"), two: with("ALBUM", "Fog (Disc One)"), held: model.HeldTags},
		"another case":     {one: sureTags(), two: with("ALBUM", "fog"), held: model.HeldTags},
		"another spelling": {one: sureTags(), two: with("ARTIST", "ann lee"), held: model.HeldTags},
		"a copy of a disc": {one: sureTags(), two: sureTags(), shelf: "Fog (CD 1)", held: model.HeldTwin},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			if c.shelf != "" {
				tags := with("ALBUM", c.shelf)
				delete(tags, "ASIN")
				testkit.Audio(t, w.library()+"/Any/x.m4b", tags)
				w.scanned(t)
			}
			testkit.Audio(t, w.path(fogFolder+"/CD1/1.mp3"), c.one)
			testkit.Audio(t, w.path(fogFolder+"/CD2/1.mp3"), c.two)
			w.watched(t)
			if got := w.onShelf(t); strings.Contains(got, "Ann Lee") {
				t.Fatalf("in the library: %s", got)
			}
			if held := w.arrival(t, fogFolder).Held(); held != c.held {
				t.Errorf("held %q", held)
			}
		})
	}
}

// What came in is in neither list until the library is read again: no other book is
// taken in before that, however the first one came in, and also after a restart.
func TestAutoBeforeRead(t *testing.T) {
	copied := func(t *testing.T, w intake) {
		testkit.Audio(t, w.path(second+"/1.mp3"), with("ALBUM", "Fog - A Novel"))
		w.watched(t)
	}
	for name, first := range map[string]func(t *testing.T, w *intake, answers *shop){
		"by itself": func(t *testing.T, w *intake, _ *shop) { w.watched(t) },
		"by hand": func(t *testing.T, w *intake, _ *shop) {
			w.pass(t)
			w.stored(t, w.planned(t, fogFolder, model.Book{Title: "Fog", Authors: []string{"Ann Lee"}, ASIN: "B000000001"}))
		},
		"before a restart": func(t *testing.T, w *intake, answers *shop) {
			w.watched(t)
			w.restart(t)
			w.serve(t, answers)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			first(t, &w, answers)
			if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
				t.Fatalf("not taken in: %s", got)
			}
			copied(t, w)
			if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
				t.Fatalf("a second copy: %s", got)
			}
			if held := w.arrival(t, second).Held(); held != model.HeldScan {
				t.Errorf("held %q", held)
			}
			w.scanned(t)
			if held := w.arrival(t, second).Held(); held != model.HeldTwin {
				t.Errorf("read: held %q", held)
			}
		})
	}
}

// refusing has the database refuse to keep anything about waiting books.
func (w intake) refusing(t *testing.T) (over func()) {
	t.Helper()
	_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE ON waiting_books BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	if err != nil {
		t.Error(err)
	}
	return func() {
		if _, err := w.db.Exec("DROP TRIGGER full"); err != nil {
			t.Error(err)
		}
	}
}

// An answer that cannot be kept is not asked for again at once, nor in the next rounds.
func TestAutoAsksNotOn(t *testing.T) {
	for name, most := range map[string]int{"before the question": 0, "after it": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			w.pass(t)
			if most == 0 {
				if err := w.note(fogFolder, func(auto *model.BookAuto) { auto.Held = model.HeldAsk }); err != nil {
					t.Fatal(err)
				}
				defer w.refusing(t)()
			} else {
				answers.hold = make(chan struct{})
				go func() {
					for len(w.arrival(t, fogFolder).Held()) == 0 {
						time.Sleep(time.Millisecond)
					}
					time.Sleep(50 * time.Millisecond)
					w.refusing(t)
					close(answers.hold)
				}()
			}
			w.autoStart()
			time.Sleep(300 * time.Millisecond)
			w.autoStart()
			time.Sleep(100 * time.Millisecond)
			w.turn.Lock()
			w.in.auto.asking = true // no more of them
			w.turn.Unlock()
			time.Sleep(20 * time.Millisecond)
			if len(answers.asked) > most {
				t.Errorf("asked %d times", len(answers.asked))
			}
		})
	}
}

// What the owner has asked for makes the book his, whatever came of it and whichever
// files come.
func TestAutoOwner(t *testing.T) {
	for name, begin := range map[string]func(w intake) error{
		"a search":  func(w intake) error { return w.AskSearch(fogFolder, nil) },
		"the ASIN":  func(w intake) error { return w.AskBook(fogFolder, nil, "") },
		"a preview": func(w intake) error { return w.AskPreview(fogFolder, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			w.pass(t)
			answers.err = audnexus.ErrBusy
			if err := begin(w); err != nil {
				t.Fatal(err)
			}
			for w.in.Asks.Busy(askAudible, fogFolder) {
				time.Sleep(time.Millisecond)
			}
			w.idle(t)
			answers.err = nil
			testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
			w.watched(t)
			if got := w.onShelf(t); got != "" {
				t.Fatalf("in the library: %s", got)
			}
			if held := w.arrival(t, fogFolder).Held(); held != model.HeldOwner {
				t.Errorf("held %q", held)
			}
		})
	}
}

// What is not the fault of the book holds it only as long as it lasts.
func TestAutoTriesAgain(t *testing.T) {
	for name, c := range map[string]struct{ hinder, mend func(t *testing.T, w intake) }{
		"no room": {func(_ *testing.T, w intake) {
			w.joiner.do = func(context.Context, string) error { return os.ErrDeadlineExceeded }
		}, func(_ *testing.T, w intake) { w.joiner.do = nil }},
		"no program": {func(_ *testing.T, w intake) { w.in.Joiner = nil }, func(_ *testing.T, w intake) { w.in.Joiner = w.joiner }},
		"a folder in the way": {func(t *testing.T, w intake) { write(t, w.library()+"/Ann Lee/Fog/note.txt", "mine") },
			func(t *testing.T, w intake) { must(t, os.RemoveAll(w.library()+"/Ann Lee")) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			c.hinder(t, w)
			w.watched(t)
			if w.arrival(t, fogFolder).Held() == "" {
				t.Fatal("no label")
			}
			c.mend(t, w)
			w.waited(t)
			w.watched(t)
			if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
				t.Errorf("not taken in: %q, %+v", got, w.arrival(t, fogFolder).Auto)
			}
		})
	}
}

package books

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// updated has the books be as after an update: nothing is marked, their files are not read
// again yet.
func (w intake) updated(t *testing.T) {
	t.Helper()
	for _, query := range []string{"DELETE FROM book_marks", "UPDATE waiting_books SET auto = ''",
		`UPDATE waiting_books SET entry = json_set(entry, '$.Again', json('true'), '$.Files',
			json((SELECT json_group_array(json(json_remove(value, '$.Said'))) FROM json_each(entry, '$.Files'))))`} {
		if _, err := w.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

func (w intake) looksTwice(t *testing.T) {
	t.Helper()
	for range 2 {
		w.watched(t)
		w.scanned(t)
	}
}

// The chapters of a book he began cannot be read, and just then he renames its folder.
func TestMarksUnchaptered(t *testing.T) {
	for name, c := range map[string]struct {
		tags model.Tags
		then func(t *testing.T, w intake)
	}{
		"after an update": {sureTags(), func(t *testing.T, w intake) { w.updated(t) }},
		"ASIN added": {with("ASIN"), func(t *testing.T, w intake) {
			testkit.Audio(t, w.path(fogFolder+"/1.m4b"), with("COMMENT", strings.Repeat("new ", 500)))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.m4b"), c.tags)
			w.pass(t)
			must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
			c.then(t, w)
			w.UseChapters(broken{})
			w.watched(t)
			must(t, os.Rename(w.path(fogFolder), w.path(newShelf+"Fog new")))
			w.UseChapters(noChapters{})
			w.looksTwice(t)
			if got := w.onShelf(t); got != "" {
				t.Errorf("taken in unasked: %s", got)
			}
		})
	}
}

// The m4b of the library names the ASIN the owner typed, its old files none. It waits when
// it comes back, also if a crash kept the book on the list after the import.
func TestMarksTypedASIN(t *testing.T) {
	for name, store := range map[string]func(t *testing.T, w intake){
		"stored": func(t *testing.T, w intake) {
			must(t, w.AskStore(fogFolder, w.arrival(t, fogFolder).Plan))
			w.idle(t)
		},
		"before a crash": func(t *testing.T, w intake) {
			must(t, w.changes[novels].Apply(w.arrival(t, fogFolder).Plan))
			w.pass(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			w.furnish(t)
			for _, file := range []string{"/1.mp3", "/2.mp3"} {
				testkit.Audio(t, w.path(fogFolder+file), with("ASIN"))
			}
			w.pass(t)
			must(t, w.Save(fogFolder, Edits{FieldASIN: "B000000001"}))
			must(t, w.preview(context.Background(), fogFolder, model.OriginOwner))
			store(t, w)
			w.scanned(t)

			must(t, os.MkdirAll(w.path(newShelf), 0o755)) // gone with the last book
			must(t, os.Rename(w.library()+"/Ann Lee/Fog", w.path(newShelf+"again")))
			w.looksTwice(t)
			if got := w.onShelf(t); got != furniture {
				t.Fatalf("taken in unasked: %s", got)
			}
			if held := w.arrival(t, newShelf+"again").Held(); held != model.HeldTried {
				t.Errorf("held %q", held)
			}
		})
	}
}

// Begun after an update, before its files are read again, it gets more files than it had
// and another folder. The one file known by name and size names an ASIN: that is enough.
// It waits still when that file is gone.
func TestMarksMoreUnread(t *testing.T) {
	const old = newShelf + "Old"
	w, answers := newAuto(t)
	answers.same = true
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	w.updated(t)
	must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
	must(t, os.Rename(w.path(fogFolder), w.path(old)))
	for _, file := range []string{"/2.mp3", "/3.mp3"} {
		testkit.Audio(t, w.path(old+file), sureTags())
	}
	w.looksTwice(t)
	if got := w.onShelf(t); got != "" {
		t.Fatalf("taken in unasked: %s", got)
	}
	if held := w.arrival(t, old).Held(); held != model.HeldOwner {
		t.Errorf("held %q", held)
	}

	must(t, os.Remove(w.path(old+"/1.mp3")))
	must(t, os.Rename(w.path(old), w.path(newShelf+"new")))
	w.looksTwice(t)
	if got := w.onShelf(t); got != "" {
		t.Errorf("taken in unasked: %s", got)
	}
}

// A bar lasts as long as marks do: a book that still lies there is seen.
func TestMarksBarSeen(t *testing.T) {
	w, _ := newAuto(t)
	clock := newClock()
	w.in.now = clock.now
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	must(t, w.bar("B000000001", model.HeldTried))
	w.watched(t)
	for _, after := range []time.Duration{marksKept - marksFresh, marksKept + 2*marksFresh} {
		w.in.now = func() time.Time { return clock.now().Add(after) }
		// Any mark kept forgets the old ones.
		must(t, w.keep([]model.MarkedBook{{ASIN: "B000000099", Why: model.HeldTried, Seen: w.in.now()}}))
		w.watched(t)
	}
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldTried || w.onShelf(t) != "" {
		t.Errorf("held %q, in the library: %q", held, w.onShelf(t))
	}
}

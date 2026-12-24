package change_test

import (
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// A move took Fog from Ann/Box/Fog to Cid/Fog, or its text was written anew there. Then
// a book went to a place, by a move or by hand. The files alone decide whether the first
// change goes back; what the history knows is told before, and holds nothing.
func TestWhatHoldsUndo(t *testing.T) {
	const from, to = "Ann/Box/Fog", "Cid/Fog"
	const other, same, byHand = "another", "the same", "one by hand"
	places := map[string]string{"equal": from, "above": "Ann/Box", "below": from + "/Sea", "beside": "Ann/Box/Sea", "its folder": to}
	for _, c := range []struct {
		first       string // the change to take back
		book, place string // the book that came later, and where to
		warned      bool
		goes        bool // while that book lies there, as it was or with other tags
		gone        bool // after it was deleted by hand
	}{
		{"move", other, "equal", true, false, true},
		{"move", other, "above", true, true, true},
		{"move", other, "below", true, false, true},
		{"move", other, "beside", false, true, true},
		{"move", same, "equal", true, false, false},
		{"move", same, "above", true, false, false},
		{"move", same, "below", true, false, false},
		{"move", same, "beside", true, false, false},
		{"move", byHand, "equal", false, false, true},
		{"move", byHand, "above", false, true, true},
		{"move", byHand, "below", false, false, true},
		{"move", byHand, "beside", false, true, true},
		{"text", same, "beside", true, false, false},
		{"text", byHand, "its folder", false, true, true}, // beside the text, which is as it was
	} {
		for _, fate := range []string{"stands", "altered", "deleted"} {
			t.Run(c.first+", "+c.book+" "+c.place+" "+fate, func(t *testing.T) {
				w := newShelf(t)
				first := w.shifted(t, from, to)
				if c.first == "text" {
					first = w.retexted(t, to)
				}
				newer, folder := int64(0), places[c.place]
				switch c.book {
				case other:
					newer = w.shifted(t, "Bob/Sea", folder).ID
				case same:
					newer = w.shifted(t, to, folder).ID
				case byHand:
					w.put(t, folder+"/y.m4b", "by hand")
				}
				w.meet(t, folder, fate, c.book == byHand)

				if got, err := w.good().Newer([]model.Change{first}); err != nil || !c.warned && got != 0 || c.warned && got != newer {
					t.Errorf("warned of %d %v, want it %v", got, err, c.warned)
				}
				want := c.goes
				if fate == "deleted" {
					want = c.gone
				}
				w.undoes(t, first, want)
			})
		}
	}
}

// meet lets the book in a folder be, writes other tags or deletes it.
func (w world) meet(t *testing.T, folder, fate string, byHand bool) {
	t.Helper()
	name := folder + "/Fog.m4b"
	if byHand {
		name = folder + "/y.m4b"
	}
	switch fate {
	case "altered":
		w.put(t, name, "other tags")
	case "deleted":
		if err := os.Remove(filepath.Join(w.folders[model.RootLibrary], name)); err != nil {
			t.Fatal(err)
		}
	}
}

// undoes takes a change back: it goes, or is refused for its files and leaves all as it
// was.
func (w world) undoes(t *testing.T, made model.Change, goes bool) {
	t.Helper()
	before := w.exact(t)
	_, err := w.good().Undo(made.ID)
	if (err == nil) != goes || err != nil && strings.Contains(err.Error(), "from change") {
		t.Errorf("%v, want it to go: %v", err, goes)
	}
	if err != nil && (!maps.Equal(w.exact(t), before) || w.state(t, made.ID) != model.StateApplied) {
		t.Errorf("%s, not as before: %v", w.state(t, made.ID), w.exact(t))
	}
}

// retexted has a book its desc.txt written anew, which is put there first.
func (w world) retexted(t *testing.T, folder string) model.Change {
	t.Helper()
	name := path.Join(folder, "desc.txt")
	w.put(t, name, oldText)
	planned, err := w.good().Preview(plan.Rewrite("Fog", name, model.ContentSum(oldText), newText, replaceTime), model.OriginOwner)
	if err = errors.Join(err, w.good().Apply(planned.ID)); err != nil {
		t.Fatal(err)
	}
	return planned
}

// The text of a book goes back only where the very text lies that was written, whatever
// the history says of the folder; and nothing is written over.
func TestWhatHoldsText(t *testing.T) {
	const folder, file = "Ann/Rain", "Ann/Rain/desc.txt"
	for name, c := range map[string]struct {
		do     func(t *testing.T, w world)
		warned bool
		goes   bool
	}{
		"nothing":         {do: func(*testing.T, world) {}, goes: true},
		"written by hand": {do: func(t *testing.T, w world) { w.put(t, file, "by hand") }},
		"written by hand and saved": {do: func(t *testing.T, w world) {
			w.put(t, file, "M\xe4r")
			planned, err := w.good().Preview(plan.Rewrite("Fog", file, model.ContentSum("M\xe4r"), "Mär", replaceTime.Add(1e9)), model.OriginOwner)
			if err = errors.Join(err, w.good().Apply(planned.ID)); err != nil {
				t.Fatal(err)
			}
		}, warned: true},
		"deleted": {do: func(t *testing.T, w world) {
			if err := os.RemoveAll(w.path(model.Place{Root: model.RootLibrary, Rel: folder})); err != nil {
				t.Fatal(err)
			}
		}},
		"another book came": {do: func(t *testing.T, w world) {
			w.shifted(t, folder, "Ann/Sun")
			w.shifted(t, "Bob/Sea", folder)
		}, warned: true},
		// Nobody can tell it from the one that was written. Both stay, one in the trash.
		"another book with the same text": {do: func(t *testing.T, w world) {
			w.shifted(t, folder, "Ann/Sun")
			w.put(t, file, newText)
		}, warned: true, goes: true},
		"another book with a text": {do: func(t *testing.T, w world) {
			w.shifted(t, folder, "Ann/Sun")
			w.put(t, file, "of another")
		}, warned: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newShelf(t)
			w.put(t, folder+"/Fog.m4b", "sound")
			made := w.retexted(t, folder)
			c.do(t, w)
			if got, err := w.good().Newer([]model.Change{made}); err != nil || (got != 0) != c.warned {
				t.Errorf("warned of %d %v, want it %v", got, err, c.warned)
			}
			w.undoes(t, made, c.goes)
		})
	}
}

// Nor is anything written through a link that is there now.
func TestTextThroughLink(t *testing.T) {
	w := newShelf(t)
	made := w.retexted(t, "Ann/Rain")
	at := w.path(model.Place{Root: model.RootLibrary, Rel: "Ann/Rain"})
	if err := errors.Join(os.Rename(at, at+"2"), os.Symlink(at+"2", at)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(made.ID); !errors.Is(err, change.ErrOccupied) {
		t.Error(err)
	}
	if text, err := os.ReadFile(at + "2/desc.txt"); err != nil || string(text) != newText {
		t.Errorf("%q %v", text, err)
	}
}

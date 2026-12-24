package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// What a later move can do to the undo of an earlier one of Fog, from Ann/Box/Fog to
// Cid/Fog. Only one of the same book refuses it, as it lies elsewhere now. Another book
// is warned of, and in the way as long as its files are.
func TestWhatHoldsUndo(t *testing.T) {
	const from, to = "Ann/Box/Fog", "Cid/Fog"
	const goes, held, later = "goes", "held", "later"
	places := map[string]string{"equal": from, "above": "Ann/Box", "below": from + "/Sea", "beside": "Ann/Box/Sea"}
	for _, c := range []struct {
		book, place                string // of the later move, and where it goes
		warned                     bool
		stands, altered, forgotten string // the undo, if that book is as it was, has other tags, was deleted by hand
	}{
		{"other", "equal", true, held, held, goes},
		{"other", "above", true, goes, goes, goes},
		{"other", "below", true, held, held, goes},
		{"other", "beside", false, goes, goes, goes},
		{"same", "equal", true, later, later, later},
		{"same", "above", true, later, later, later},
		{"same", "below", true, later, later, later},
		{"same", "beside", false, later, later, later},
	} {
		for fate, want := range map[string]string{"stands": c.stands, "altered": c.altered, "deleted": c.forgotten} {
			t.Run(c.book+" "+c.place+" "+fate, func(t *testing.T) {
				w := newShelf(t)
				first := w.shifted(t, from, to)
				source := to
				if c.book == "other" {
					source = "Bob/Sea"
				}
				second := w.shifted(t, source, places[c.place])
				file := filepath.Join(w.folders[model.RootLibrary], second.Folder, "Fog.m4b")
				switch fate {
				case "altered":
					w.put(t, second.Folder+"/Fog.m4b", "other tags")
				case "deleted":
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
				}
				before := w.exact(t)

				if newer, err := w.good().Newer([]model.Change{first}); err != nil || (newer == second.ID) != c.warned || !c.warned && newer != 0 {
					t.Errorf("warned of %d %v, want it %v", newer, err, c.warned)
				}
				_, err := w.good().Undo(first.ID)
				got := goes
				if errors.As(err, new(*change.LaterError)) {
					got = later
				} else if err != nil {
					got = held
				}
				if got != want || got != goes && !maps.Equal(w.exact(t), before) {
					t.Errorf("%s, want %s: %v, %v", got, want, err, w.exact(t))
				}
			})
		}
	}
}

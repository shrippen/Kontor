package library_test

import (
	"errors"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
)

// ARTIST and ARTISTS, ALBUMARTIST and ALBUMARTISTS are one protected field
// (T-03), whichever of the two is stored; the credit is its own.
func TestKeptPlural(t *testing.T) {
	w := editing(t)
	for one, other := range map[string]string{"ARTIST": "ARTISTS", "ARTISTS": "ARTIST", "ALBUMARTIST": "ALBUMARTISTS", "ALBUMARTISTS": "ALBUMARTIST"} {
		if err := w.library.SetKept(editFolder, one, library.GuardField); err != nil {
			t.Fatal(err)
		}
		writes := model.Change{Folder: editFolder, Proposed: true, Steps: []model.Step{{After: model.Tags{other: {"x"}}}}}
		if err := w.changes.Spares(writes); !errors.Is(err, change.ErrKept) {
			t.Errorf("%s kept, %s written: %v", one, other, err)
		}
		writes.Steps[0].After = model.Tags{other + "_CREDIT": {"x"}}
		if err := w.changes.Spares(writes); err != nil {
			t.Errorf("%s kept, credit written: %v", one, err)
		}

		if err := w.library.SetKept(editFolder, other, library.FreeField); err != nil {
			t.Fatal(err)
		}
		if kept, err := w.library.Kept(editFolder); err != nil || len(kept) != 0 {
			t.Errorf("%s freed as %s: %q %v", one, other, kept, err)
		}
	}
}

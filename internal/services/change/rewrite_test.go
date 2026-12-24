package change_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

const oldText, newText = "M\xfcller", "Müller"

var textPlace = model.Place{Root: model.RootLibrary, Rel: bookFolder + "/desc.txt"}

// rewriting stores the change that saves the text of a book anew.
func (w world) rewriting(t *testing.T) model.Change {
	t.Helper()
	abs := w.path(textPlace)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(oldText), 0o644); err != nil {
		t.Fatal(err)
	}
	planned, err := w.good().Preview(plan.Rewrite("Fog", textPlace.Rel, model.ContentSum(oldText), newText, replaceTime), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// checkRewritten makes sure the new text lies where the old one was, which is
// in the trash.
func (w world) checkRewritten(t *testing.T, what string, planned model.Change) {
	t.Helper()
	for place, want := range map[model.Place]string{textPlace: newText, planned.Steps[0].To: oldText} {
		if got, err := os.ReadFile(w.path(place)); err != nil || string(got) != want {
			t.Errorf("%s: %s: %q, %v", what, place, got, err)
		}
	}
}

// An error at any step leaves all as before.
func TestRewriteFails(t *testing.T) {
	for at := range 2 {
		w := newShelf(t)
		planned := w.rewriting(t)
		before := w.snapshot(t)
		if err := w.service(w.failing(at, testkit.FailError, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("at %d: %v", at, err)
		}
		if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateFailed {
			t.Errorf("at %d: %s %v", at, w.state(t, planned.ID), got)
		}
	}
}

// A crash at any step of it or of its undo is repaired.
func TestRewriteCrash(t *testing.T) {
	for _, how := range crashes {
		for at := range 2 {
			what := fmt.Sprintf("how %d at %d", how, at)
			w := newShelf(t)
			planned := w.rewriting(t)
			before := w.snapshot(t)

			crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			w.checkRewritten(t, what, planned)

			crash(t, func() { _, _ = w.service(w.failing(at, how, nil)).Undo(planned.ID) })
			if err := w.good().Repair(); err != nil {
				t.Fatalf("%s: undo: %v", what, err)
			}
			if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateUndone {
				t.Errorf("%s: after undo: %s %v", what, w.state(t, planned.ID), got)
			}
		}
	}
}

// An undo that fails leaves the new text there.
func TestRewriteUndoFails(t *testing.T) {
	for at := range 2 {
		w := newShelf(t)
		planned := w.rewriting(t)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := w.service(w.failing(at, testkit.FailError, nil)).Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
			t.Errorf("at %d: %v", at, err)
		}
		w.checkRewritten(t, fmt.Sprintf("at %d", at), planned)
	}
}

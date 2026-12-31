package change_test

import (
	"bytes"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// An m4b with the subtitle in "©st3" comes in with it as SUBTITLE alone, and
// undo gives the same tree.
func TestBookOldSubtitle(t *testing.T) {
	w := newShelf(t)
	planned := w.bookWith(t, readyBook, func(path string) {
		testkit.Audio(t, path, model.Tags{"TITLE": {"part"}, "SERIES": {"Old"}, "MOOD": {"mine"}, "SPARE": {"a spare long enough"}})
		testkit.OldSubtitle(t, path, "SPARE", "Then")
	})
	stored, err := w.good().Preview(planned, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	before := w.snapshot(t)
	if err := w.good().Apply(stored.ID); err != nil {
		t.Fatal(err)
	}

	w.checkBook(t, "old subtitle", before)
	written, err := os.ReadFile(w.path(model.Place{Root: model.RootLibrary, Rel: bookFile}))
	if err != nil || bytes.Contains(written, []byte("\xa9st3")) {
		t.Errorf("the old subtitle is still there: %v", err)
	}

	if _, err := w.good().Undo(stored.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("after undo: %v", got)
	}
}

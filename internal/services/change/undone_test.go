package change_test

import (
	"errors"
	"testing"

	"kontor/internal/services/change"
)

// A change the owner took back already is done; one that never was applied is
// refused.
func TestUndoUnlessDone(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := w.good().UndoUnlessDone(planned.ID); !errors.Is(err, change.ErrState) {
		t.Fatal(err)
	}
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := w.good().UndoUnlessDone(planned.ID); err != nil {
			t.Fatal(err)
		}
	}
}

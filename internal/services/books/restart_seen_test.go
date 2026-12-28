package books

import (
	"errors"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Another book takes the name before the program is back: the move to the
// other lane is not done to it.
func TestLaneOfAnotherBook(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	lane := w.arrival(t, fogFolder).OtherLane()

	joins, _ := w.keeping(t)
	unbegun(t, joins, func() error { return w.AskLane(fogFolder, lane) })

	w.restart(t)
	must(t, os.RemoveAll(w.path(fogFolder)))
	testkit.Audio(t, w.path(fogFolder+"/sea.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bo"}})
	w.pass(t)
	joins, _ = w.keeping(t)
	resumed(t, joins)
	if _, err := os.Stat(w.path(fogFolder + "/sea.mp3")); err != nil {
		t.Errorf("the new book was moved: %v", err)
	}
	if err := joins.Err(askLane, fogFolder); !errors.Is(err, ErrChanged) {
		t.Errorf("told %v", err)
	}
}

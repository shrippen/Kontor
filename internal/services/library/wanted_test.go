package library_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// misplaced are the albums the maintenance says belong elsewhere, and why.
func misplaced(t *testing.T, w world) []string {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hints {
		if h.Kind == model.HintFolder || h.Kind == model.HintRule || h.Kind == model.HintCase {
			out = append(out, fmt.Sprint(h.Kind, " ", h.Card.Folder))
		}
	}
	slices.Sort(out)
	return out
}

// Where the albums belong holds at once after a move and after it is taken
// back, the special rule too, without a scan.
func TestMisplacedAfterMove(t *testing.T) {
	w := collection(t)
	before := misplaced(t, w.world)
	excluded := len(w.preview(t).Moves)

	done := w.move(t)
	if got := misplaced(t, w.world); len(got) != 0 {
		t.Errorf("after the move: %q", got)
	}
	w.back(t, done.Run)
	// The run itself has worked it out, before any page asks.
	if n := len(w.rows(t, "SELECT folder FROM wanted")); n == 0 {
		t.Error("nothing is wanted after the run")
	}
	if got := misplaced(t, w.world); !slices.Equal(got, before) {
		t.Errorf("after taking back:\n%q\nwant\n%q", got, before)
	}
	if n := len(w.preview(t).Moves); n != excluded {
		t.Errorf("%d albums to move all, want %d", n, excluded)
	}
}

// A changed title shows at once where the album belongs now.
func TestMisplacedAfterEdit(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Album["ALBUM"] = "Mist"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskWrite(editFolder, w.settled(t).Planned); err != nil {
		t.Fatal(err)
	}
	if done := w.settled(t); done.Failed != nil {
		t.Fatal(done.Failed)
	}

	misplaced(t, w)
	wanted, err := w.albums.Wanted()
	if err != nil || !strings.HasSuffix(wanted[editFolder].Path, "] Mist") {
		t.Errorf("after the edit: %+v %v", wanted, err)
	}
}

// Taking a run back that was broken off offers the rest, also after a start.
func TestHalfBack(t *testing.T) {
	w := collection(t)
	done := w.move(t)
	none := func() {
		t.Helper()
		if run, stand, err := w.library.HalfBack(); err != nil || run != 0 || len(stand) != 0 {
			t.Errorf("run %d with %d left, %v", run, len(stand), err)
		}
	}
	none()

	w.step = func(int) { w.library.StopRun() }
	if err := w.library.AskBack(done.Run); err != nil {
		t.Fatal(err)
	}
	w.stage(t, library.StageDone)
	w.step = nil
	all, err := w.library.Stands(done.Run)
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	w.start(t)
	if run, stand, err := w.library.HalfBack(); err != nil || run != done.Run || len(stand) != len(all) {
		t.Fatalf("run %d with %d left, want %d with %d, %v", run, len(stand), done.Run, len(all), err)
	}

	w.back(t, done.Run)
	none()
}

// An undo outside of a run is followed in the background, before a page asks.
func TestMisplacedAfterUndo(t *testing.T) {
	w := collection(t)
	queue := served(t)
	w.library.UseJobs(queue, func() (int64, error) { return 0, nil })
	w.changes.OnApplied(w.library.Changed)
	before := w.rows(t, "SELECT folder, path, rule FROM wanted ORDER BY folder")

	done := w.move(t)
	stand, err := w.library.Stands(done.Run)
	if err != nil {
		t.Fatal(err)
	}
	for _, made := range stand {
		if _, err := w.changes.Undo(made.ID); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(editWait)
	for !slices.Equal(w.rows(t, "SELECT folder, path, rule FROM wanted ORDER BY folder"), before) {
		if time.Now().After(deadline) {
			t.Fatalf("wanted %q, want %q", w.rows(t, "SELECT folder, path, rule FROM wanted ORDER BY folder"), before)
		}
		time.Sleep(time.Millisecond)
	}
}

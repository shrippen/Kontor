package library_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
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

// The rest of a run is offered after taking it back was broken off, albums left
// out included, until the program ends; not for undos from the history.
func TestHalfBack(t *testing.T) {
	w := collection(t)
	done := w.move(t)
	offered := func(want int) {
		t.Helper()
		run, stand, err := w.library.HalfBack()
		if err != nil || len(stand) != want || (want > 0) != (run == done.Run) {
			t.Errorf("run %d with %d left, want %d, %v", run, len(stand), want, err)
		}
	}
	stands := func() []model.Change {
		t.Helper()
		all, err := w.library.Stands(done.Run)
		if err != nil || len(all) < 3 {
			t.Fatal(all, err)
		}
		return all
	}

	// A file of the newest album changed: it is left out, then the run is stopped.
	newest, err := w.changes.Get(stands()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range newest.Steps {
		if step.To.Root == model.RootLibrary {
			if err := os.WriteFile(filepath.Join(w.folders[model.RootLibrary], step.To.Rel), []byte("other"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.step = func(int) { w.library.StopRun() }
	if err := w.library.AskBack(done.Run); err != nil {
		t.Fatal(err)
	}
	if now := w.stage(t, library.StageDone); len(now.Skipped) != 1 {
		t.Fatalf("left out: %+v", now)
	}
	w.step = nil
	offered(len(stands()))

	// To the end, one left out: nothing was broken off.
	if err := w.library.AskBack(done.Run); err != nil {
		t.Fatal(err)
	}
	w.stage(t, library.StageDone)
	if left, err := w.library.Stands(done.Run); err != nil || len(left) != 1 {
		t.Fatal("stand:", left, err)
	}
	offered(0)

	w.start(t)
	offered(0)

	// Undone by the history alone.
	w = collection(t)
	done = w.move(t)
	if _, err := w.changes.Undo(stands()[0].ID); err != nil {
		t.Fatal(err)
	}
	offered(0)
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

// A change that ends while the proposals are worked out, maybe too late to be
// seen, has them worked out once more.
func TestMisplacedWhileWorkedOut(t *testing.T) {
	w := collection(t)
	queue := served(t)
	w.library.UseJobs(queue, func() (int64, error) { return 0, nil })
	w.changes.OnApplied(w.library.Changed)
	const all = "SELECT folder, path, rule FROM wanted ORDER BY folder"
	before := w.rows(t, all)
	done := w.move(t)
	stand, err := w.library.Stands(done.Run)
	if err != nil {
		t.Fatal(err)
	}

	// Stands for one that has read what there is.
	begun, end := make(chan struct{}), make(chan struct{})
	job := jobs.Job{Kind: "library.wanted", Run: func(ctx context.Context) error {
		close(begun)
		select {
		case <-end:
		case <-ctx.Done(): // the test failed before
		}
		return nil
	}}
	if err := queue.Add(job); err != nil {
		t.Fatal(err)
	}
	<-begun
	for _, made := range stand {
		if _, err := w.changes.Undo(made.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(queue.List()); n != 2 {
		t.Errorf("%d jobs, want the one that runs and one more", n)
	}
	close(end)

	for deadline := time.Now().Add(editWait); !slices.Equal(w.rows(t, all), before); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("wanted %q, want %q", w.rows(t, all), before)
		}
	}
}

// A change that ends when a run has worked the proposals out, but still counts
// as running, has them worked out once more.
func TestMisplacedAtRunsEnd(t *testing.T) {
	w := collection(t)
	var run int64
	armed := func() bool { // every album is done: the run works the proposals out
		now := w.library.Many()
		return run > 0 && now.Total > 0 && now.Done+len(now.Skipped) == now.Total
	}
	// Once the catalogue is read, too late to be seen.
	hooked := testkit.BetweenWhen(t, w.db, "FROM tracks", armed, func() {
		stand, err := repos.NewChanges(w.db).OfRun(run)
		if err == nil {
			_, err = w.changes.Undo(stand[0].ID)
		}
		if err != nil {
			t.Error(err)
		}
	})
	w.library = library.New(repos.NewAlbums(hooked), repos.NewMark(w.db), w.folders, w.rules)
	w.library.UseChanges(w.changes, served(t))
	w.library.UseRuns(repos.NewChanges(w.db), served(t))
	w.library.UseJobs(served(t), func() (int64, error) { return 0, nil })
	w.changes.OnApplied(w.library.Changed)

	preview := w.preview(t)
	run = 1
	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	w.stage(t, library.StageDone)
	for deadline := time.Now().Add(editWait); len(w.rows(t, "SELECT folder FROM wanted")) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the album taken back is not proposed")
		}
	}
}

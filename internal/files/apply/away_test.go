package apply_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// awayKinds are retirements of a folder and of a loose file.
var awayKinds = map[string]func(w crossWorld) model.Change{
	"folder": func(w crossWorld) model.Change {
		var held []plan.Held
		for _, name := range []string{"CD1/1.flac", "CD1/2.flac"} {
			held = append(held, plan.Held{Name: name, Sum: w.track(place(model.RootBackup, "Fog/"+name)).Sum})
		}
		return w.preview(plan.Retire("Fog", held, oldTime))
	},
	"loose": func(w crossWorld) model.Change { return w.retired("Fog.flac", "") },
}

// swapped runs fn while an empty folder lies where backup was, as an empty mount
// point does, and says what came into it.
func (w crossWorld) swapped(fn func()) (came []string) {
	w.t.Helper()
	dir := w.folders[model.RootBackup]
	w.must(errors.Join(os.Rename(dir, dir+".away"), os.Mkdir(dir, 0o755)))
	fn()
	for path := range testkit.Tree(w.t, dir) {
		if path != dir {
			came = append(came, path)
		}
	}
	w.must(errors.Join(os.RemoveAll(dir), os.Rename(dir+".away", dir)))
	return came
}

// sumsIn are the sums of the files of a root.
func (w crossWorld) sumsIn(root model.Root) (out []string) {
	for _, sum := range testkit.Tree(w.t, w.folders[root]) {
		if sum != "folder" && sum != emptySum {
			out = append(out, sum)
		}
	}
	slices.Sort(out)
	return out
}

// emptySum is that of the lock in the trash.
const emptySum = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// whole makes sure every original is there exactly once, all of them on the
// side the state of the change says.
func (w crossWorld) whole(what string, id int64, sums []string) {
	w.t.Helper()
	full, empty := model.RootBackup, model.RootTrash
	found, err := w.service().Get(id)
	w.must(err)
	switch {
	case found.State == model.StateApplied && found.Kind != model.ChangeUndo,
		found.State == model.StateFailed && found.Kind == model.ChangeUndo:
		full, empty = empty, full
	case found.State != model.StateApplied && found.State != model.StateFailed:
		w.t.Errorf("%s: state %s", what, found.State)
	}
	if in, out := w.sumsIn(full), w.sumsIn(empty); !slices.Equal(in, sums) || len(out) > 0 {
		w.t.Errorf("%s (%s %s): %d files in %s and %d in %s, want %d and 0", what, found.Kind, found.State, len(in), full, len(out), empty, len(sums))
	}
	w.tidy(what)
}

// After a crash, a start that finds an empty folder where backup was does
// nothing; the next one with backup ends the change.
func TestBackupSwappedAfterCrash(t *testing.T) {
	for _, on := range append(boundaries(t), single) {
		for kind, planned := range awayKinds {
			for name, undo := range map[string]bool{"retire": false, "undo": true} {
				t.Run(on.name+"/"+kind+"/"+name, func(t *testing.T) {
					t.Parallel()
					everyTrip(0, []how{crashBefore, crashAfter, crashHalf}, func(at trip) bool {
						return crashedAway(t, on, planned, undo, at)
					})
				})
			}
		}
	}
}

// crashedAway is one crash of TestBackupSwappedAfterCrash; false once the run
// is through before its mishap.
func crashedAway(t *testing.T, on disks, planned func(w crossWorld) model.Change, undo bool, at trip) bool {
	w := newCross(t, on)
	change := planned(w)
	sums, what := w.sumsIn(model.RootBackup), fmt.Sprintf("%+v", at)
	if undo {
		w.must(w.service().Apply(change.ID))
	}

	writer, tripping := w.writer(at)
	died := dies(func() {
		if undo {
			_, _ = w.serviceOf(writer).Undo(change.ID)
		} else {
			_ = w.serviceOf(writer).Apply(change.ID)
		}
	})
	if !died {
		return tripping.done > 0
	}
	id := w.newest()

	came := w.swapped(func() {
		if err := w.service().Repair(); err == nil {
			t.Errorf("%s: repaired without backup", what)
		}
		if state := w.state(id); state != model.StateRunning {
			t.Errorf("%s: state %s without backup", what, state)
		}
	})
	if len(came) > 0 {
		t.Errorf("%s: came into the empty folder: %v", what, came)
	}
	w.must(w.service().Repair())
	w.whole(what, id, sums)
	return true
}

func (w crossWorld) newest() int64 {
	w.t.Helper()
	list, err := w.service().List(1)
	w.must(err)
	return list[0].ID
}

// A mark left of a change that is over goes with the next one.
func TestBackupMarkLeftOver(t *testing.T) {
	w := newCross(t, single)
	mark := func(id int64) string {
		return filepath.Join(w.folders[model.RootBackup], fmt.Sprintf("%sopen-%d", model.OwnPrefix, id))
	}
	first := w.retired("Fog.flac", "")
	w.must(w.service().Apply(first.ID))
	w.must(os.WriteFile(mark(first.ID), nil, 0o644)) // as a crash right after the end leaves it

	second := w.retired("Sea.flac", "")
	w.must(w.service().Apply(second.ID))
	left := testkit.Tree(t, w.folders[model.RootBackup])
	delete(left, filepath.Join(w.folders[model.RootBackup], lastingMark))
	if got := slices.Collect(maps.Keys(left)); len(got) != 1 {
		t.Errorf("left in backup: %v", got)
	}
}

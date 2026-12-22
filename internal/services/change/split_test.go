package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	mixFolder = "preview/Mix"
	mixSteps  = 4
	mixRest   = "cover.jpg"
)

// The files of each album of the mixed folder; the second has a disc folder.
var mixParts = map[string][]string{
	"preview/Mix - Fog": {"01.flac", "01.lrc"},
	"preview/Mix - Sea": {"CD2/02.flac", "CD2/back.jpg"},
}

// leftovers says whether a file of no album stays in the old folder.
type leftovers int

const (
	restStays leftovers = iota
	noRest
)

func (l leftovers) String() string { return [...]string{"rest", "no rest"}[l] }

// mixed makes the folder of two albums and returns the tree of the inbox.
func (w world) mixed(t *testing.T, rest leftovers) map[string]string {
	t.Helper()
	names := []string{}
	for _, files := range mixParts {
		names = append(names, files...)
	}
	if rest == restStays {
		names = append(names, mixRest)
	}
	for _, name := range names {
		w.write(t, mixFolder+"/"+name, name)
	}
	return testkit.Tree(t, w.folders[model.RootInbox])
}

func (w world) write(t *testing.T, rel, content string) {
	t.Helper()
	abs := filepath.Join(w.folders[model.RootInbox], rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// splitting is the plan of the split, not stored.
func (w world) splitting(t *testing.T) model.Change {
	t.Helper()
	var parts []plan.Part
	for _, to := range []string{"preview/Mix - Fog", "preview/Mix - Sea"} {
		part := plan.Part{To: model.Place{Root: model.RootInbox, Rel: to}}
		for _, name := range mixParts[to] {
			sum, err := scan.SumAt(w.folders, model.Place{Root: model.RootInbox, Rel: mixFolder + "/" + name})
			if err != nil {
				t.Fatal(err)
			}
			part.Held = append(part.Held, plan.Held{Name: name, Sum: sum})
		}
		parts = append(parts, part)
	}
	planned, err := plan.Split(mixFolder, parts)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

func (w world) plannedSplit(t *testing.T) model.Change {
	t.Helper()
	planned, err := w.good().Preview(w.splitting(t), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// checkSplit checks that every file is in its album's folder, and that the
// old folder holds the rest or is gone.
func (w world) checkSplit(t *testing.T, rest leftovers) {
	t.Helper()
	inbox := w.folders[model.RootInbox]
	for to, files := range mixParts {
		for _, name := range files {
			if got, err := os.ReadFile(filepath.Join(inbox, to, name)); err != nil || string(got) != name {
				t.Errorf("%s/%s: %q %v", to, name, got, err)
			}
		}
	}
	old, err := scan.Names(w.folders, model.Place{Root: model.RootInbox, Rel: mixFolder})
	if rest == noRest {
		if _, err := os.Stat(filepath.Join(inbox, mixFolder)); err == nil {
			t.Errorf("the old folder is still there: %v", old)
		}
		return
	}
	if err != nil || len(old) != 1 || old[0] != mixRest {
		t.Errorf("the old folder holds %v %v", old, err)
	}
}

// One change moves each album to its folder and leaves the rest; undo gives
// back the same tree.
func TestSplitAndUndo(t *testing.T) {
	for _, rest := range []leftovers{restStays, noRest} {
		t.Run(rest.String(), func(t *testing.T) {
			w := newWorld(t)
			inbox := w.mixed(t, rest)
			planned := w.plannedSplit(t)
			if len(planned.Steps) != mixSteps {
				t.Fatalf("%d steps", len(planned.Steps))
			}

			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			w.checkSplit(t, rest)

			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Fatal(err)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
				t.Errorf("inbox differs after undo: %v", got)
			}
			if state := w.state(t, planned.ID); state != model.StateUndone {
				t.Errorf("state %s", state)
			}
		})
	}
}

// An error at any step of the split or of its undo takes that back.
func TestSplitErrorAtEveryStep(t *testing.T) {
	for _, rest := range []leftovers{restStays, noRest} {
		for at := range mixSteps {
			w := newWorld(t)
			inbox := w.mixed(t, rest)
			planned := w.plannedSplit(t)

			failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
			if err := w.service(failing).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s at %d: %v", rest, at, err)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) || w.state(t, planned.ID) != model.StateFailed {
				t.Errorf("%s at %d: not taken back: %v", rest, at, got)
			}

			planned = w.plannedSplit(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			moved := testkit.Tree(t, w.folders[model.RootInbox])
			failing = &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at}
			if _, err := w.service(failing).Undo(planned.ID); !errors.Is(err, testkit.ErrFail) {
				t.Errorf("%s at %d: undo: %v", rest, at, err)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, moved) || w.state(t, planned.ID) != model.StateApplied {
				t.Errorf("%s at %d: undo not taken back: %v", rest, at, got)
			}
		}
	}
}

// A crash before, during and after any step of the split or of its undo is
// repaired.
func TestSplitCrashAtEveryStep(t *testing.T) {
	for _, rest := range []leftovers{restStays, noRest} {
		for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
			for at := range mixSteps {
				w := newWorld(t)
				inbox := w.mixed(t, rest)
				planned := w.plannedSplit(t)

				failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
				crash(t, func() { _ = w.service(failing).Apply(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: crash %d at %d: %v", rest, how, at, err)
				}
				if state := w.state(t, planned.ID); state != model.StateApplied {
					t.Errorf("%s: crash %d at %d: state %s", rest, how, at, state)
				}
				w.checkSplit(t, rest)

				failing = &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: at, How: how}
				crash(t, func() { _, _ = w.service(failing).Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: undo crash %d at %d: %v", rest, how, at, err)
				}
				if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) || w.state(t, planned.ID) != model.StateUndone {
					t.Errorf("%s: undo crash %d at %d: %s, inbox %v", rest, how, at, w.state(t, planned.ID), got)
				}
			}
		}
	}
}

// Neither album's folder may be there, and no plan is stored then.
func TestSplitTargetTaken(t *testing.T) {
	for to := range mixParts {
		w := newWorld(t)
		w.mixed(t, restStays)
		w.write(t, to+"/else.txt", "else")

		if _, err := w.good().Preview(w.splitting(t), model.OriginOwner); !errors.Is(err, change.ErrOccupied) {
			t.Errorf("%s: %v, want ErrOccupied", to, err)
		}
	}
}

// Undo is refused, and nothing moves, when a file of the split is gone or
// changed or something lies at its old place.
func TestSplitUndoRefused(t *testing.T) {
	cases := map[string]struct {
		spoil func(t *testing.T, w world)
		want  error
	}{
		"changed": {func(t *testing.T, w world) { w.write(t, "preview/Mix - Fog/01.lrc", "other") }, change.ErrChanged},
		"gone": {func(t *testing.T, w world) {
			if err := os.Remove(filepath.Join(w.folders[model.RootInbox], "preview/Mix - Sea/CD2/02.flac")); err != nil {
				t.Fatal(err)
			}
		}, change.ErrChanged},
		"occupied": {func(t *testing.T, w world) { w.write(t, mixFolder+"/01.flac", "new") }, change.ErrChanged},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.mixed(t, restStays)
			planned := w.plannedSplit(t)
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			c.spoil(t, w)
			inbox := testkit.Tree(t, w.folders[model.RootInbox])

			if _, err := w.good().Undo(planned.ID); !errors.Is(err, c.want) {
				t.Errorf("undo: %v, want %v", err, c.want)
			}
			if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, inbox) {
				t.Errorf("inbox changed: %v", got)
			}
		})
	}
}

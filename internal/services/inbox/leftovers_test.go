package inbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
)

// Only what joining left on purpose is marked. A file that came during the
// import is searched like any other: the library may not have it.
func TestLeftovers(t *testing.T) {
	joining := model.Change{Joins: []string{"01.flac"}}
	for _, name := range []string{"01.flac", "01.lrc"} {
		place := model.Place{Root: model.RootInbox, Rel: mix + "/" + name}
		joining.Steps = append(joining.Steps,
			model.Step{Kind: model.StepCopy, From: place, To: model.Place{Root: model.RootLibrary, Rel: "A/" + name}},
			model.Step{Kind: model.StepMove, From: place, To: model.Place{Root: model.RootTrash, Rel: "t/" + name}})
	}
	plain := joining
	plain.Joins = nil

	for name, c := range map[string]struct {
		done   model.Change
		late   string
		marked bool
	}{
		"joined":              {joining, "", true},
		"joined, a late file": {joining, "late.flac", false},
		"plain, a late file":  {plain, "late.flac", false},
	} {
		w := newMix(t)
		found, err := w.matches.All()
		if err != nil {
			t.Fatal(err)
		}
		row := found[mix]
		row.Damaged = []model.Damaged{{File: "01.flac", What: model.Cut}}
		for _, gone := range []string{"01.flac", "01.lrc"} {
			if err := os.Remove(filepath.Join(w.folders[model.RootInbox], mix, gone)); err != nil {
				t.Fatal(err)
			}
		}
		if c.late != "" {
			w.audio(t, c.late, model.Tags{"ALBUM": {"Sky"}, "TITLE": {"Late"}})
		}

		if err := w.leftovers(context.Background(), row, c.done); err != nil {
			t.Fatal(err)
		}
		now, err := w.matches.All()
		if err != nil {
			t.Fatal(err)
		}
		if f, there := now[mix]; there != c.marked || (there && f.Problem.Kind != model.ProblemLeft) {
			t.Errorf("%s: row %v, problem %q", name, there, f.Problem)
		} else if f.Damaged != nil {
			t.Errorf("%s: a file that is gone is named damaged: %v", name, f.Damaged)
		}
	}
}

// The mark stays also for a folder that was moved and not searched since.
func TestLeftoversMoved(t *testing.T) {
	w := newMix(t)
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	row := found[mix]
	row.Tries = unsearched
	place := model.Place{Root: model.RootInbox, Rel: mix + "/01.flac"}
	joined := model.Change{Joins: []string{"01.flac"}, Steps: []model.Step{
		{Kind: model.StepMove, From: place, To: model.Place{Root: model.RootTrash, Rel: "t/01.flac"}}}}
	if err := os.Remove(filepath.Join(w.folders[model.RootInbox], place.Rel)); err != nil {
		t.Fatal(err)
	}
	if err := w.leftovers(context.Background(), row, joined); err != nil {
		t.Fatal(err)
	}

	if err := w.Pass(context.Background(), time.Now().Add(time.Hour), OnlySearch); err != nil {
		t.Fatal(err)
	}
	if found, err = w.matches.All(); err != nil || found[mix].Problem.Kind != model.ProblemLeft {
		t.Errorf("problem %q, %v", found[mix].Problem, err)
	}
}

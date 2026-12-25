package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// shifted moves a book of one file from one folder to another: the one that was moved
// there, else a new one.
func (w world) shifted(t *testing.T, from, to string) model.Change {
	t.Helper()
	const moved = "Fog.m4b"
	name := moved
	if there, err := scan.Exists(w.folders, model.Place{Root: model.RootLibrary, Rel: from + "/" + moved}); err != nil || !there {
		name = "x.m4b"
		w.put(t, from+"/"+name, "text of "+from)
	}
	held := []plan.Held{{Name: name, Sum: w.sum(t, model.Place{Root: model.RootLibrary, Rel: from + "/" + name})}}
	text := model.Place{Root: model.RootLibrary, Rel: from + "/desc.txt"}
	if there, err := scan.Exists(w.folders, text); err == nil && there {
		held = append(held, plan.Held{Name: "desc.txt", Sum: w.sum(t, text)})
	}
	planned, err := plan.Move(plan.Relocation{Title: "Fog", From: from, To: to, M4B: name, Name: moved, Held: held})
	if err == nil {
		planned, err = w.good().Preview(planned, model.OriginOwner)
	}
	if err = errors.Join(err, w.good().Apply(planned.ID)); err != nil {
		t.Fatal(err)
	}
	return planned
}

// A later change that put a book around the old place or into it, or took one from
// there, had better go back first, and is named. What came by hand or before is not.
func TestUndoOrder(t *testing.T) {
	const from, to = "Ann/Box/[Fog]", "Ann/Fog"
	for name, c := range map[string]struct {
		moves [][2]string // later changes
		undo  bool        // the last of them is taken back
		file  string      // or this came by hand
		newer int         // the one of moves that is named, from 1; 0: none
		stays bool        // something is in the way of the first
	}{
		"one came around it":       {moves: [][2]string{{"Bob/Sea", "Ann/Box"}}, newer: 1},
		"one came into it":         {moves: [][2]string{{"Bob/Sea", from + "/Sea"}}, newer: 1, stays: true},
		"one around it left":       {moves: [][2]string{{"Ann/Box", "Ann/Sea"}}, newer: 1},
		"one came and left":        {moves: [][2]string{{"Bob/Sea", "Ann/Box"}, {"Ann/Box", "Ann/Sea"}}, newer: 2},
		"one came and went back":   {moves: [][2]string{{"Bob/Sea", "Ann/Box"}}, undo: true},
		"beside it":                {moves: [][2]string{{"Bob/Sea", "Ann/Box/Sea"}}},
		"beside it, a longer name": {moves: [][2]string{{"Bob/Sea", from + "0"}, {"Bob/Ice", "Ann/Bo"}}},
		"one around it by hand":    {file: "Ann/Box/y.m4b"},
		"discs around it by hand":  {file: "Ann/Box/CD1/1.mp3"},
		"loose at the author":      {file: "Ann/y.m4b"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newShelf(t)
			made := []model.Change{w.shifted(t, from, to)}
			for _, one := range c.moves {
				made = append(made, w.shifted(t, one[0], one[1]))
			}
			if c.undo {
				if _, err := w.good().Undo(made[len(made)-1].ID); err != nil {
					t.Fatal(err)
				}
				made = made[:len(made)-1]
			}
			if c.file != "" {
				w.put(t, c.file, "other")
			}

			want := int64(0)
			if c.newer > 0 {
				want = made[c.newer].ID
			}
			if got, err := w.good().Newer(made[:1]); err != nil || got != want {
				t.Errorf("%d %v, want %d", got, err, want)
			}
			if got, err := w.good().Newer(made); err != nil || got != 0 {
				t.Errorf("together: %d %v", got, err)
			}
			w.undoAny(t, made, c.stays)
		})
	}
}

// undoAny takes back the oldest change first, then all from the newest on: each goes
// back or changes nothing. stays says that the oldest cannot go first.
func (w world) undoAny(t *testing.T, made []model.Change, stays bool) {
	t.Helper()
	order := slices.Clone(made)
	slices.Reverse(order)
	for i, one := range append(made[:1:1], order...) {
		before := w.exact(t)
		_, err := w.good().Undo(one.ID)
		if i == 0 && (err != nil) != stays {
			t.Error(err)
		}
		if err != nil && !maps.Equal(w.exact(t), before) {
			t.Errorf("change %d: %v, but %v", one.ID, err, w.exact(t))
		}
	}
}

// A book moved twice goes back in two steps, though the second folder is around the
// first one it left.
func TestUndoOrderSameBook(t *testing.T) {
	w := newShelf(t)
	first := w.shifted(t, "Ann/Box/[Fog]", "Ann/Fog")
	second := w.shifted(t, "Ann/Fog", "Ann/Box")
	if _, err := w.good().Undo(first.ID); !errors.Is(err, change.ErrChanged) {
		t.Error(err)
	}
	if _, err := w.good().Undo(second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.good().Undo(first.ID); err != nil {
		t.Error(err)
	}
}

// An undo that a crash cut short is finished, whatever came beside it meanwhile.
func TestUndoOrderCrash(t *testing.T) {
	for _, dies := range crashes {
		w := newShelf(t)
		planned := w.shifted(t, "Ann/Box/[Fog]", "Ann/Fog")
		crash(t, func() { _, _ = w.service(w.failing(0, dies, nil)).Undo(planned.ID) })
		w.put(t, "Ann/Box/y.m4b", "other")
		if err := w.good().Repair(); err != nil || w.state(t, planned.ID) != model.StateUndone {
			t.Errorf("how %d: %v, %s", dies, err, w.state(t, planned.ID))
		}
		if _, err := os.Stat(filepath.Join(w.folders[model.RootLibrary], "Ann/Box/[Fog]/x.m4b")); err != nil {
			t.Errorf("how %d: %v", dies, err)
		}
	}
}

// The music may lie in one another: an album that was replaced comes back beside
// what its artist has loose.
func TestUndoOrderMusic(t *testing.T) {
	w := newWorld(t)
	planned := w.planned(t, ".flac")
	if err := w.good().Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	w.put(t, "Artist/loose.flac", "other")
	if _, err := w.good().Undo(planned.ID); err != nil {
		t.Error(err)
	}
	if got := w.library(t); !strings.Contains(strings.Join(keysOf(got), " "), "loose.flac") {
		t.Error(got)
	}
}

func keysOf(tree map[string]string) (out []string) {
	for name := range tree {
		out = append(out, name)
	}
	return out
}

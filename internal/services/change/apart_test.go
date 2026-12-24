package change_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
)

// shifted moves a book of one file from one folder to another.
func (w world) shifted(t *testing.T, from, to string) model.Change {
	t.Helper()
	w.put(t, from+"/x.m4b", "text of "+from)
	sum := w.sum(t, model.Place{Root: model.RootLibrary, Rel: from + "/x.m4b"})
	planned, err := plan.Move(plan.Relocation{Title: "Fog", From: from, To: to, M4B: "x.m4b", Name: "Fog.m4b", Held: []plan.Held{{Name: "x.m4b", Sum: sum}}})
	if err == nil {
		planned, err = w.good().Preview(planned, model.OriginOwner)
	}
	if err = errors.Join(err, w.good().Apply(planned.ID)); err != nil {
		t.Fatal(err)
	}
	return planned
}

// An undo puts no book into another or around one, but for one it lies in already.
func TestUndoApart(t *testing.T) {
	const from, to = "Ann/Box/[Fog]", "Ann/Fog"
	for name, c := range map[string]struct {
		move string // a later change moved a book here
		file string // or it came by hand
		book string // refused for it, "" when not
	}{
		"in a book of a later change": {move: "Ann/Box", book: "Ann/Box"},
		"around one":                  {move: from + "/Sea", book: from + "/Sea"},
		"in a book by hand":           {file: "Ann/Box/y.m4b", book: "Ann/Box"},
		"in a book of discs":          {file: "Ann/Box/CD1/1.mp3", book: "Ann/Box"},
		"around one of discs":         {file: from + "/Sea/CD1/1.mp3", book: from + "/Sea"},
		"beside one":                  {file: "Ann/Box/Sea/y.m4b"},
		"beside what is no book":      {file: "Ann/Box/._y.m4b"},
		"beside a text":               {file: "Ann/Box/y.txt"},
		"loose at the author":         {file: "Ann/y.m4b"},
		"loose in the library":        {file: "y.m4b"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newShelf(t)
			planned := w.shifted(t, from, to)
			var later int64
			if c.move != "" {
				later = w.shifted(t, "Bob/Sea", c.move).ID
			} else {
				w.put(t, c.file, "other")
			}
			before := w.exact(t)

			_, err := w.good().Undo(planned.ID)
			if c.book == "" {
				if err != nil {
					t.Error(err)
				}
				return
			}
			in, ok := errors.AsType[*change.InBookError](err)
			if !ok || in.Folder != c.book || in.Later != later || !errors.Is(err, change.ErrOccupied) {
				t.Errorf("%v", err)
			}
			if got := w.exact(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateApplied {
				t.Errorf("%s %v", w.state(t, planned.ID), got)
			}
			if later == 0 {
				return
			}
			if _, err := w.good().Undo(later); err != nil {
				t.Error(err)
			}
			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Error("in this order it goes:", err)
			}
		})
	}
}

// An undo that a crash cut short is finished, whatever came beside it meanwhile.
func TestUndoApartCrash(t *testing.T) {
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
func TestUndoApartMusic(t *testing.T) {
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

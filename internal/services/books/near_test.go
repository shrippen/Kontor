package books

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// inTurn moves the books of the folders named, one run after the other.
func (w intake) inTurn(t *testing.T, runs [][]string) {
	t.Helper()
	for _, run := range runs {
		fixes, _ := w.offers(t)
		fixes = slices.DeleteFunc(fixes, func(fix FolderFix) bool { return !slices.Contains(run, fix.Folder) })
		if len(fixes) != len(run) {
			t.Fatalf("%+v", fixes)
		}
		w.movesAtOnce(t, fixes)
		w.rescan(t)
	}
}

func (w intake) newer(t *testing.T, changes []model.Change) int64 {
	t.Helper()
	id, err := w.Newer(novels, changes)
	must(t, err)
	return id
}

// A later change nearby that cannot go back any more holds up no book: A to C came
// from the folder a loose book left after them.
func TestBackNextToLost(t *testing.T) {
	for name, c := range map[string]struct {
		lose func(t *testing.T, folder string)
		last string // what becomes of the later run
	}{
		"other tags": {func(t *testing.T, folder string) {
			testkit.Audio(t, folder+"/Loose.m4b", model.Tags{"ALBUM": {"Other"}, "ARTIST": {"Ann"}})
		}, "0 of 1, Loose since"},
		"deleted": {func(t *testing.T, folder string) { must(t, os.RemoveAll(folder)) }, "0 of 1, Loose gone"},
	} {
		t.Run(name, func(t *testing.T) {
			w := sound(t, map[string]audio{"Ann/Rain/l.m4b": {"Loose", "Ann"}, "Ann/Rain/[A]/a.m4b": {"A", "Ann"}, "Ann/Rain/[B]/a.m4b": {"B", "Ann"}, "Ann/Rain/[C]/a.m4b": {"C", "Ann"}, "Ann/[D]/a.m4b": {"D", "Ann"}})
			before := testkit.Tree(t, w.library())
			w.inTurn(t, [][]string{{"Ann/Rain/[A]", "Ann/Rain/[B]", "Ann/Rain/[C]", "Ann/[D]"}, {"Ann/Rain"}})
			c.lose(t, w.annPath("Loose"))
			if got := w.back(t, 2); got != c.last {
				t.Error(got)
			}
			if got := w.back(t, 1); got != "4 of 4" {
				t.Error(got)
			}
			got := testkit.Tree(t, w.library())
			for name, sum := range before {
				if path.Base(name) != "l.m4b" && got[name] != sum {
					t.Errorf("no %s", name)
				}
			}
		})
	}
}

// Nor does a book that was imported into the old folder, and is gone.
func TestBackNextToImport(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	old := filepath.Join(w.library(), fog.Change.Folder, "x")
	testkit.Audio(t, old+"/a.m4b", model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann Lee"}})
	w.rescan(t)
	before := testkit.Tree(t, w.library())
	w.holding(t)()
	picks, _, _ := w.moves(t)
	must(t, w.AskFolders(novels, picks))
	if got := w.ended(t); got != "1 of 1" {
		t.Fatal(got)
	}
	must(t, os.RemoveAll(filepath.Dir(old)))
	fog = w.planned(t, fogFolder, fogBook)
	w.stored(t, fog)
	must(t, os.RemoveAll(filepath.Dir(old)))
	if stand, err := w.Back(novels, 1); err != nil || w.newer(t, stand) != fog.Change.ID {
		t.Errorf("%+v %v", stand, err)
	}

	if got := w.back(t, 1); got != "1 of 1" {
		t.Error(got)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("%v, want %v", got, before)
	}
}

// Another book came to the very place a book left. Said before; and once it is gone, or
// was moved on and cannot go back, nothing holds the first any more.
func TestBackSamePlace(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(t *testing.T, w intake)
		want string
	}{
		"it lies there": {func(*testing.T, intake) {}, "0 of 1, Sun old"},
		"deleted":       {func(t *testing.T, w intake) { must(t, os.RemoveAll(w.annPath("Rain"))) }, "1 of 1"},
		"moved on": {func(t *testing.T, w intake) {
			testkit.Audio(t, w.annPath("Rain/Rain.m4b"), model.Tags{"ALBUM": {"Snow"}, "ARTIST": {"Ann"}})
			w.rescan(t)
			w.inTurn(t, [][]string{{"Ann/Rain"}})
			testkit.Audio(t, w.annPath("Snow/Snow.m4b"), model.Tags{"ALBUM": {"Other"}, "ARTIST": {"Ann"}})
		}, "1 of 1"},
	} {
		t.Run(name, func(t *testing.T) {
			w := sound(t, map[string]audio{"Ann/Rain/p.m4b": {"Sun", "Ann"}, "Ann/x/q.m4b": {"Rain", "Ann"}})
			w.inTurn(t, [][]string{{"Ann/Rain"}, {"Ann/x"}})
			c.do(t, w)
			if stand, err := w.Back(novels, 1); err != nil || w.newer(t, stand) < 2 {
				t.Errorf("no warning: %v", err)
			}
			if got := w.back(t, 1); got != c.want {
				t.Error(got)
			}
		})
	}
}

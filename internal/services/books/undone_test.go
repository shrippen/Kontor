package books

import (
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// runs moves books of a random library in up to three runs, some of what is offered
// in each, and returns how many runs moved any.
func (w intake) runs(t *testing.T, dice *rand.Rand) (n int64) {
	t.Helper()
	for range 3 {
		fixes, _ := w.offers(t)
		fixes = slices.DeleteFunc(fixes, func(FolderFix) bool { return dice.IntN(3) == 0 })
		if len(fixes) == 0 {
			continue
		}
		w.movesAtOnce(t, fixes)
		w.rescan(t)
		n++
	}
	return n
}

// nests are the pairs of books of which one lies in the folder of the other, by their
// sums: both stay the same wherever they lie.
func (w intake) nests(t *testing.T) map[[2]string]bool {
	t.Helper()
	at := map[string]string{} // folder → sum
	for name, sum := range testkit.Tree(t, w.library()) {
		rel, err := filepath.Rel(w.library(), name)
		if err == nil && scan.Music(rel) && path.Dir(rel) != "." {
			at[path.Dir(rel)] = sum
		}
	}
	out := map[[2]string]bool{}
	for folder, sum := range at {
		for up := path.Dir(folder); up != "."; up = path.Dir(up) {
			if other := at[up]; other != "" {
				out[[2]string{sum, other}] = true
			}
		}
	}
	return out
}

// jungles runs a test on many random libraries whose books were moved in runs.
func jungles(t *testing.T, test func(t *testing.T, w intake, runs int64, dice *rand.Rand, before map[string]string, nests map[[2]string]bool)) {
	t.Helper()
	const trees = 300
	var moved, twice atomic.Int32
	t.Run("trees", func(t *testing.T) {
		for seed := range uint64(trees) {
			t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
				t.Parallel()
				dice := rand.New(rand.NewPCG(seed, 2))
				books, others := jungle(dice)
				w := sound(t, books, others...)
				before, nests := testkit.Tree(t, w.library()), w.nests(t)
				n := w.runs(t, dice)
				if n == 0 {
					return
				}
				moved.Add(1)
				if n > 1 {
					twice.Add(1)
				}
				maps.Copy(nests, w.nests(t))
				if test(t, w, n, dice, before, nests); t.Failed() {
					t.Logf("%q\n%q", slices.Sorted(maps.Keys(books)), others)
				}
			})
		}
	})
	t.Logf("%d moved, %d in several runs", moved.Load(), twice.Load())
	if moved.Load() < trees/2 || twice.Load() < trees/20 {
		t.Error("the trees prove little")
	}
}

// Taken back in their order, the newest run first, all runs give back the library as
// it was, however books lay in one another.
func TestBackJungle(t *testing.T) {
	jungles(t, func(t *testing.T, w intake, runs int64, _ *rand.Rand, before map[string]string, _ map[[2]string]bool) {
		for run := runs; run > 0; run-- {
			must(t, w.AskBack(novels, run))
			for w.in.Fixes.Busy(askFix, novels) {
				time.Sleep(time.Millisecond)
			}
			if now, err := w.Fixing(novels); err != nil || len(now.Skipped) > 0 || now.Done != now.Total {
				t.Errorf("run %d: %+v %v", run, now, err)
			}
		}
		if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
			t.Errorf("%v, want %v", got, before)
		}
	})
}

// In any order a change goes back as a whole or changes nothing, and no file is lost or
// written over. Before one book comes to lie in another it never lay in, a later change
// is named that had better go back first.
func TestBackJungleAnyOrder(t *testing.T) {
	var warned, nested, refused atomic.Int32
	jungles(t, func(t *testing.T, w intake, _ int64, dice *rand.Rand, before map[string]string, nests map[[2]string]bool) {
		all, err := w.changes[novels].List(99)
		must(t, err)
		sums := sumsOf(before)
		dice.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		for _, one := range all {
			made, err := w.changes[novels].Get(one.ID)
			must(t, err)
			newer, err := w.Newer(novels, []model.Change{made})
			must(t, err)
			if newer != 0 {
				warned.Add(1)
			}
			was := testkit.Tree(t, w.library())

			_, err = w.changes[novels].Undo(made.ID)
			now := testkit.Tree(t, w.library())
			if err != nil {
				refused.Add(1)
				if !maps.Equal(now, was) {
					t.Errorf("%d: %v, but %v, was %v", made.ID, err, now, was)
				}
			}
			if !slices.Equal(sumsOf(now), sums) {
				t.Errorf("%d: %v, had %v", made.ID, now, before)
			}
			for pair := range w.nests(t) {
				if nests[pair] {
					continue
				}
				nested.Add(1)
				if nests[pair] = true; newer == 0 {
					t.Errorf("%d: a book lies in another, and nothing was said", made.ID)
				}
			}
		}
	})
	t.Logf("%d warned, %d nested, %d refused", warned.Load(), nested.Load(), refused.Load())
	if warned.Load() == 0 || nested.Load() == 0 || refused.Load() == 0 {
		t.Error("no order was wrong")
	}
}

// sumsOf are the contents of the files of a tree, in order.
func sumsOf(tree map[string]string) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Values(tree)), func(sum string) bool { return sum == "folder" })
}

// Books that lay in the folder of another go back into it: it was there before them.
func TestBackIntoSeries(t *testing.T) {
	for name, c := range map[string]struct {
		books map[string]audio
		runs  [][]string // the folders to move
	}{
		"a series":         {map[string]audio{"Ann/Rain/l.m4b": {"Loose", "Ann"}, "Ann/Rain/[A]/a.m4b": {"A", "Ann"}, "Ann/Rain/[B]/a.m4b": {"B", "Ann"}}, [][]string{{"Ann/Rain/[A]", "Ann/Rain/[B]"}}},
		"another author":   {map[string]audio{"Anne/l.m4b": {"Loose", "Ann"}, "Anne/[A]/a.m4b": {"A", "Ann"}, "Anne/[B]/a.m4b": {"B", "Ann"}}, [][]string{{"Anne/[A]", "Anne/[B]"}}},
		"the series later": {map[string]audio{"Ann/Rain/l.m4b": {"Loose", "Ann"}, "Ann/Rain/[A]/a.m4b": {"A", "Ann"}}, [][]string{{"Ann/Rain/[A]"}, {"Ann/Rain"}}},
	} {
		t.Run(name, func(t *testing.T) {
			w := sound(t, c.books)
			before := testkit.Tree(t, w.library())
			w.inTurn(t, c.runs)
			if len(c.runs) == 2 { // the later run had better go first
				if stand, err := w.Back(novels, 1); err != nil || w.newer(t, stand) != 2 {
					t.Errorf("%+v %v", stand, err)
				}
			}
			for run := len(c.runs); run > 0; run-- {
				if got := w.back(t, int64(run)); strings.Contains(got, ",") {
					t.Error(got)
				}
			}
			if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
				t.Errorf("%v, want %v", got, before)
			}
		})
	}
}

// A folder nobody may look into on the way to the old place is told as such.
func TestBackShutWay(t *testing.T) {
	if os.Geteuid() == 0 && !unprivileged() {
		t.Skip("root opens everything")
	}
	w, before := movedAll(t, map[string]string{"S/[A]": "A", "[B]": "B"})
	must(t, os.Mkdir(w.annPath("S"), 0))
	t.Cleanup(func() { _ = os.Chmod(w.annPath("S"), 0o755) })
	w.back(t, 1)
	if now, err := w.Fixing(novels); err != nil || len(now.Skipped) != 1 || toldBack(now.Skipped[0]) != "A shut Ann/S |" {
		t.Errorf("%+v %v", now, err)
	}
	must(t, os.Chmod(w.annPath("S"), 0o755))
	if got := w.back(t, 1); got != "1 of 1" {
		t.Error("the advice did not help:", got)
	}
	holdsAll(t, w.library(), before)
}

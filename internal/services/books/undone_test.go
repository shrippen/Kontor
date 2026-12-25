package books

import (
	"cmp"
	"fmt"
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
func jungles(t *testing.T, cases []uint64, test func(t *testing.T, w intake, runs int64, dice *rand.Rand, before map[string]string, nests map[[2]string]bool)) {
	t.Helper()
	var moved, twice atomic.Int32
	t.Run("trees", func(t *testing.T) {
		for _, seed := range cases {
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
	if n := int32(len(cases)); moved.Load() < n/2 || twice.Load() < n/20 {
		t.Error("the trees prove little")
	}
}

// Taken back in their order, the newest run first, all runs give back the library as
// it was, however books lay in one another.
func TestBackJungle(t *testing.T) {
	jungles(t, seeds(300, 100), func(t *testing.T, w intake, runs int64, _ *rand.Rand, before map[string]string, _ map[[2]string]bool) {
		for run := runs; run > 0; run-- {
			must(t, w.AskBack(novels, run))
			w.fixed()
			if now, err := w.Fixing(novels); err != nil || len(now.Skipped) > 0 || now.Done != now.Total {
				t.Errorf("run %d: %+v %v", run, now, err)
			}
		}
		if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
			t.Errorf("%v, want %v", got, before)
		}
	})
}

// In any order a move or a text goes back as a whole or changes nothing, and no file is
// lost or written over, though books are deleted, tagged anew and put there by hand
// meanwhile. It goes back just if its files lie as it left them and nothing is in the way.
// Before one book that Kontor moved comes to lie in another it never lay in, a later
// change is named that had better go back first.
func TestBackJungleAnyOrder(t *testing.T) {
	var warned, nested, refused, texts atomic.Int32
	// Rarely does a book come to lie in another. In these it does, which is what the
	// warning before is for.
	nesting := []uint64{153, 200, 209, 220, 286}
	jungles(t, seeds(300, 60, nesting...), func(t *testing.T, w intake, _ int64, dice *rand.Rand, before map[string]string, nests map[[2]string]bool) {
		was := map[string]string{} // the new sum of a book with other tags → the first one
		first := func(pair [2]string) [2]string {
			return [2]string{cmp.Or(was[pair[0]], pair[0]), cmp.Or(was[pair[1]], pair[1])}
		}
		know := func() {
			for pair := range w.nests(t) {
				nests[first(pair)] = true
			}
		}
		w.oldTexts(t, dice)
		w.refill(t, dice, was)
		all, err := w.changes[novels].List(99)
		must(t, err)
		dice.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		meddled := dice.IntN(2) == 0
		for _, one := range all {
			if meddled {
				w.meddle(t, dice, was, all)
			}
			know()
			made, err := w.changes[novels].Get(one.ID)
			must(t, err)
			newer, err := w.Newer(novels, []model.Change{made})
			must(t, err)
			if newer != 0 {
				warned.Add(1)
			}
			had := w.all(t)

			_, err = w.changes[novels].Undo(made.ID)
			now := w.all(t)
			if free := w.free(had, made); free != (err == nil) {
				t.Errorf("%s %d: %v, by the files it goes: %v: %v", made.Kind, made.ID, err, free, had)
			}
			if err != nil {
				refused.Add(1)
				if !maps.Equal(now, had) {
					t.Errorf("%d: %v, but %v, was %v", made.ID, err, now, had)
				}
			} else if made.Kind == model.ChangeText {
				texts.Add(1)
			}
			if !slices.Equal(sumsOf(now), sumsOf(had)) {
				t.Errorf("%d: %v, had %v", made.ID, now, had)
			}
			for pair := range w.nests(t) {
				if nests[first(pair)] || first(pair)[0] == laidByHand || first(pair)[1] == laidByHand {
					continue
				}
				nested.Add(1)
				if nests[first(pair)] = true; newer == 0 {
					t.Errorf("%d: a book lies in another, and nothing was said", made.ID)
				}
			}
		}
	})
	t.Logf("%d warned, %d nested, %d refused, %d texts back", warned.Load(), nested.Load(), refused.Load(), texts.Load())
	if texts.Load() == 0 || warned.Load() == 0 || nested.Load() == 0 || refused.Load() == 0 {
		t.Error("no order was wrong")
	}
}

// retag gives a book of one file other tags, and notes in was which it is.
func retag(t *testing.T, name, album, author string, was map[string]string) {
	t.Helper()
	old, err := scan.Sum(name)
	must(t, err)
	testkit.Audio(t, name, model.Tags{"ALBUM": {album}, "ARTIST": {author}, "GENRE": {strconv.Itoa(len(was))}}) // no two are the same
	sum, err := scan.Sum(name)
	must(t, err)
	was[sum] = cmp.Or(was[old], old)
}

// refill has a run move other books into the very folders that the runs before left, or
// into those around them.
func (w intake) refill(t *testing.T, dice *rand.Rand, was map[string]string) {
	t.Helper()
	made, err := w.changes[novels].List(99)
	must(t, err)
	for _, one := range made {
		author, album, _ := strings.Cut(one.Replaces, "/")
		album, _, _ = strings.Cut(album, "/")
		var others []string
		for name := range testkit.Tree(t, w.library()) {
			if scan.Music(name) && !strings.HasPrefix(name, filepath.Join(w.library(), one.Folder)+"/") {
				others = append(others, name)
			}
		}
		if album == "" || len(others) == 0 {
			continue
		}
		slices.Sort(others)
		retag(t, others[dice.IntN(len(others))], album, author, was)
	}
	w.rescan(t)
	fixes, _ := w.offers(t)
	w.movesAtOnce(t, fixes)
	w.rescan(t)
}

// oldTexts has runs save the texts of some books, one of them twice.
func (w intake) oldTexts(t *testing.T, dice *rand.Rand) {
	t.Helper()
	for range 2 {
		for _, name := range slices.Sorted(maps.Keys(testkit.Tree(t, w.library()))) {
			if scan.Music(name) && filepath.Dir(name) != w.library() && dice.IntN(2) == 0 {
				write(t, filepath.Dir(name)+"/desc.txt", "M\xfcller "+strconv.Itoa(dice.IntN(3)))
			}
		}
		w.rescan(t)
		if picks := w.picks(t); len(picks) > 0 {
			must(t, w.AskTexts(novels, picks))
		}
		w.fixed()
	}
	w.rescan(t)
}

// laidByHand is what was has for a book that was put there by hand: no change tells of it.
const laidByHand = "by hand"

// all is what lies in the library and the trash.
func (w intake) all(t *testing.T) map[string]string {
	t.Helper()
	out := testkit.Tree(t, w.library())
	if trash := w.folders[novels][model.RootTrash]; trash != "" {
		if _, err := os.Stat(trash); err == nil {
			for name, sum := range testkit.Tree(t, trash) {
				if sum != "folder" {
					out[name] = sum
				}
			}
		}
	}
	return out
}

// meddle does by hand what an owner may: it deletes a book, gives it other tags or
// another text, and puts a new one where a change has to do with.
func (w intake) meddle(t *testing.T, dice *rand.Rand, was map[string]string, made []model.Change) {
	t.Helper()
	tree := testkit.Tree(t, w.library())
	for _, name := range slices.Sorted(maps.Keys(tree)) {
		if tree[name] == "folder" || !scan.Music(name) {
			continue
		}
		switch dice.IntN(16) {
		case 0:
			must(t, os.Remove(name))
		case 1:
			retag(t, name, "Other", "Ann", was)
		case 2:
			write(t, filepath.Dir(name)+"/desc.txt", "by hand")
		}
	}
	if one := made[dice.IntN(len(made))]; dice.IntN(4) == 0 {
		folder := []string{one.Folder, one.Replaces}[dice.IntN(2)]
		if folder != "" && folder != "." {
			name := filepath.Join(w.library(), folder, fmt.Sprintf("hand %d.m4b", dice.IntN(3)))
			testkit.Audio(t, name, model.Tags{"ALBUM": {"Hand"}, "ARTIST": {"Ann"}, "GENRE": {"hand " + strconv.Itoa(dice.IntN(1e9))}})
			sum, err := scan.Sum(name)
			must(t, err)
			was[sum] = laidByHand
		}
	}
}

// free says by the files alone whether a change can go back: those it made lie as it
// left them, and for a move there are no others, and nothing is in the way of the old
// folder.
func (w intake) free(tree map[string]string, made model.Change) bool {
	left := map[string]bool{}
	for _, step := range made.Steps {
		if step.To.Root != model.RootLibrary {
			continue
		}
		name := filepath.Join(w.library(), step.To.Rel)
		if left[name] = true; tree[name] != step.FromSum {
			return false
		}
	}
	if made.Kind == model.ChangeText {
		return true
	}
	old := filepath.Join(w.library(), made.Replaces)
	for name, sum := range tree {
		if sum == "folder" || left[name] {
			continue
		}
		if strings.HasPrefix(name, filepath.Join(w.library(), made.Folder)+"/") || strings.HasPrefix(name, old+"/") || strings.HasPrefix(old+"/", name+"/") {
			return false
		}
	}
	return true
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

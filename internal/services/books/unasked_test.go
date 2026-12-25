package books

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

const newShelf = "auto/Audiobooks/"

// A book the owner began with or took back is his under any name and at any depth.
func TestAutoMovedOwner(t *testing.T) {
	const above = newShelf + "Ann Lee"
	begun := func(t *testing.T, w *intake, folder string) {
		w.pass(t)
		must(t, w.Save(folder, Edits{FieldTitle: "Mist"}))
	}
	undone := func(t *testing.T, w *intake, _ string) {
		w.watched(t)
		w.takesBack(t)
	}
	crashed := func(t *testing.T, w *intake, folder string) { // before the book left the list
		w.pass(t)
		must(t, w.preview(context.Background(), folder, model.OriginAuto))
		must(t, w.changes[novels].Apply(w.arrival(t, folder).Plan))
		w.pass(t)
		w.takesBack(t)
	}
	for how, hold := range map[string]func(t *testing.T, w *intake, folder string){"begun": begun, "taken back": undone, "taken back after a crash": crashed} {
		for name, c := range map[string]struct {
			files    []string
			from, to string
		}{
			"renamed":                      {[]string{"1.mp3"}, fogFolder, newShelf + "Fog new"},
			"deeper":                       {[]string{"1.mp3"}, fogFolder, above + "/Fog"},
			"higher":                       {[]string{"1.mp3"}, above + "/Fog", fogFolder},
			"on discs, renamed":            {[]string{"CD1/1.mp3", "CD2/1.mp3"}, fogFolder, newShelf + "Fog new"},
			"onto the name of another one": {[]string{"1.mp3"}, newShelf + "Fog (1)", fogFolder},
		} {
			t.Run(how+", "+name, func(t *testing.T) {
				t.Parallel()
				w, _ := newAuto(t)
				w.furnish(t)
				for _, file := range c.files {
					testkit.Audio(t, w.path(c.from+"/"+file), sureTags())
				}
				unit := strings.Join(strings.Split(c.from, "/")[:3], "/")
				hold(t, &w, unit)
				if name == "onto the name of another one" {
					testkit.Audio(t, w.path(c.to+"/1.mp3"), with("TITLE", "another"))
					w.watched(t)
					must(t, os.RemoveAll(w.path(c.to)))
				}
				must(t, os.MkdirAll(path.Dir(w.path(c.to)), 0o755))
				must(t, os.Rename(w.path(c.from), w.path(c.to)))
				w.scanned(t)
				w.watched(t)
				if got := w.onShelf(t); got != furniture {
					t.Errorf("taken in unasked: %s", got)
				}
			})
		}
	}
}

// So is one begun or taken back before Kontor kept its files, once a look saw it.
func TestAutoMovedOlder(t *testing.T) {
	for name, hold := range map[string]func(t *testing.T, w intake){
		"begun":      func(t *testing.T, w intake) { w.pass(t); must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"})) },
		"taken back": func(t *testing.T, w intake) { w.watched(t); w.takesBack(t) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			w.furnish(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			hold(t, w)
			if _, err := w.db.Exec("DELETE FROM book_marks"); err != nil {
				t.Fatal(err)
			}
			w.watched(t)
			must(t, os.Rename(w.path(fogFolder), w.path(newShelf+"Fog new")))
			w.watched(t)
			if got := w.onShelf(t); got != furniture {
				t.Errorf("taken in unasked: %s", got)
			}
		})
	}
}

// Joined with more files than it had, or split, a book that is his stays his.
func TestAutoJoinedOwner(t *testing.T) {
	part := func(n int) model.Tags { return with("TITLE", strings.Repeat("part ", 200*n)) } // each of another size
	discs := func(t *testing.T, w intake) {
		for n := 1; n <= 3; n++ {
			testkit.Audio(t, w.path(fmt.Sprintf("%sFog CD%d/1.mp3", newShelf, n)), part(n))
		}
	}
	for name, c := range map[string]struct {
		lay   func(t *testing.T, w intake)
		begun string
		then  func(t *testing.T, w intake)
	}{
		"joined": {discs, "Fog CD1", func(t *testing.T, w intake) {
			must(t, os.Mkdir(w.path(newShelf+"Fog"), 0o755))
			for _, n := range []string{"1", "2", "3"} {
				must(t, os.Rename(w.path(newShelf+"Fog CD"+n), w.path(newShelf+"Fog/CD"+n)))
			}
		}},
		"away, more and renamed": {func(t *testing.T, w intake) { testkit.Audio(t, w.path(fogFolder+"/CD1/1.mp3"), part(1)) }, "Fog", func(t *testing.T, w intake) {
			show := w.hide(t, fogFolder)
			w.watched(t)
			show()
			for n := 2; n <= 3; n++ {
				testkit.Audio(t, w.path(fmt.Sprintf("%s/CD%d/1.mp3", fogFolder, n)), part(n))
			}
			must(t, os.Rename(w.path(fogFolder), w.path(newShelf+"Ann Lee - Fog")))
		}},
		"a new part alone": {discs, "Fog CD1", func(t *testing.T, w intake) {
			w.hide(t, newShelf+"Fog CD1")
			w.hide(t, newShelf+"Fog CD2")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			w.furnish(t)
			c.lay(t, w)
			w.pass(t)
			must(t, w.AskPreview(newShelf+c.begun, Edits{FieldTitle: "Mist"}))
			w.idle(t)
			c.then(t, w)
			w.scanned(t)
			w.watched(t)
			if got := w.onShelf(t); got != furniture {
				t.Errorf("taken in unasked: %s", got)
			}
		})
	}
}

// Another book in the folder of one that is his is held there, and free in one of its own.
func TestAutoSwappedOwner(t *testing.T) {
	const old, sea = newShelf + "Old", newShelf + "Sea"
	begun := func(t *testing.T, w intake) { w.pass(t); must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"})) }
	undone := func(t *testing.T, w intake) { w.watched(t); w.takesBack(t) }
	for name, hold := range map[string]func(t *testing.T, w intake){
		"begun": begun, "taken back": undone, "begun, after a look": begun, "taken back, after a look": undone,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			answers.same = true
			w.furnish(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			hold(t, w)
			w.watched(t)
			must(t, os.Rename(w.path(fogFolder), w.path(old)))
			if strings.HasSuffix(name, "a look") {
				w.watched(t)
			}
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob Ray"}, "ASIN": {"B000000002"}})
			w.watched(t)
			if got := w.onShelf(t); got != furniture {
				t.Fatalf("in the old folder: %s", got)
			}
			must(t, os.Rename(w.path(fogFolder), w.path(sea)))
			for range 2 {
				w.watched(t)
				w.scanned(t)
			}
			if got := w.onShelf(t); !strings.Contains(got, "Bob Ray/Sea/Sea.m4b") || strings.Contains(got, "Fog") {
				t.Errorf("in the library: %s, held %q", got, w.arrival(t, sea).Held())
			}
		})
	}
}

// Its files may get an ASIN, or another, in its new folder: it stays his there.
func TestAutoRetaggedOwner(t *testing.T) {
	const renamed = newShelf + "Fog new"
	for name, tags := range map[string]model.Tags{"it had none": with("ASIN"), "it had another": with("ASIN", "B000000007")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			answers.same = true
			for _, file := range []string{"/1.mp3", "/2.mp3"} {
				testkit.Audio(t, w.path(fogFolder+file), tags)
			}
			w.pass(t)
			must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
			must(t, os.Rename(w.path(fogFolder), w.path(renamed)))
			w.watched(t)
			for _, file := range []string{"/1.mp3", "/2.mp3"} {
				testkit.Audio(t, w.path(renamed+file), with("COMMENT", strings.Repeat("new ", 500)))
			}
			for range 2 {
				w.watched(t)
			}
			if found := w.arrival(t, renamed); w.onShelf(t) != "" || found.Held() != model.HeldOwner {
				t.Errorf("held %q, in the library: %q", found.Held(), w.onShelf(t))
			}
		})
	}
}

// A book that came in once waits when it comes again, though the library has it no more.
func TestAutoCameAgain(t *testing.T) {
	for name, comes := range map[string]func(t *testing.T, w intake){
		"by itself": func(t *testing.T, w intake) { w.watched(t) },
		"before a crash": func(t *testing.T, w intake) {
			w.pass(t)
			must(t, w.preview(context.Background(), fogFolder, model.OriginAuto))
			must(t, w.changes[novels].Apply(w.arrival(t, fogFolder).Plan))
			w.pass(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			w.furnish(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			comes(t, w)
			w.scanned(t)
			must(t, os.RemoveAll(w.library()+"/Ann Lee"))
			w.scanned(t)
			testkit.Audio(t, w.path(newShelf+"Fog new/1.mp3"), sureTags())
			w.watched(t)
			if held := w.arrival(t, newShelf+"Fog new").Held(); held != model.HeldTried || w.onShelf(t) != furniture {
				t.Errorf("held %q, in the library: %q", held, w.onShelf(t))
			}
		})
	}
}

// One taken back is his at once, also if nothing was kept when it came in.
func TestAutoUndoneRenamed(t *testing.T) {
	w, _ := newAuto(t)
	w.furnish(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if _, err := w.db.Exec("DELETE FROM book_marks"); err != nil {
		t.Fatal(err)
	}
	all, err := w.changes[novels].List(1)
	must(t, err)
	_, err = w.changes[novels].Undo(all[0].ID)
	must(t, err)
	must(t, os.Rename(w.path(fogFolder), w.path(newShelf+"Fog new")))
	for range 2 {
		w.watched(t)
		w.scanned(t)
	}
	if got := w.onShelf(t); got != furniture {
		t.Errorf("taken in unasked: %s", got)
	}
}

// Before a book is read again after an update, nobody knows its ASIN: a name and a size kept
// then would hold others.
func TestMarksWaitForReading(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
	for _, before := range []string{"DELETE FROM book_marks", "UPDATE waiting_books SET auto = '', entry = json_remove(json_set(entry, '$.Again', json('true')), '$.Files[0].Said')"} {
		if _, err := w.db.Exec(before); err != nil {
			t.Fatal(err)
		}
	}
	w.scanned(t) // ends before the inbox is read
	testkit.Audio(t, w.path(newShelf+"Sea/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob Ray"}, "ASIN": {"B000000002"}})
	w.watched(t)
	if got := w.onShelf(t); got != "Bob Ray/Sea/Sea.m4b" {
		t.Errorf("in the library: %q", got)
	}
}

// Parts of one length have the same names and sizes in many books: these are others.
func TestAutoSameSizes(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
	w.idle(t)
	testkit.Audio(t, w.path(newShelf+"Sea/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob Ray"}, "ASIN": {"B000000002"}})
	fog, err := os.Stat(w.path(fogFolder + "/1.mp3"))
	must(t, err)
	sea, err := os.Stat(w.path(newShelf + "Sea/1.mp3"))
	if err != nil || sea.Size() != fog.Size() {
		t.Fatalf("no use: %d and %d bytes, %v", fog.Size(), sea.Size(), err)
	}
	w.watched(t)
	if got := w.onShelf(t); got != "Bob Ray/Sea/Sea.m4b" {
		t.Errorf("in the library: %q", got)
	}
}

// What was not seen for a year is forgotten. A look has what still lies there be seen.
func TestMarksEnd(t *testing.T) {
	w, _ := newAuto(t)
	clock := newClock()
	w.in.now = clock.now
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	testkit.Audio(t, w.path(newShelf+"Sea/2.mp3"), with("ASIN", "B000000002"))
	w.pass(t)
	must(t, w.Save(fogFolder, Edits{FieldTitle: "Mist"}))
	must(t, w.Save(newShelf+"Sea", Edits{FieldTitle: "Sea"}))
	w.hide(t, newShelf+"Sea")
	for _, c := range []struct {
		after time.Duration
		want  int
	}{{time.Hour, 2}, {marksKept + 2*marksFresh, 1}} {
		w.in.now = func() time.Time { return clock.now().Add(c.after) }
		w.watched(t)
		found, err := w.in.Waiting.Marked([]string{"B000000001", "B000000002"}, nil)
		must(t, err)
		if len(found) != c.want {
			t.Errorf("after %v: %+v", c.after, found)
		}
	}
}

// furniture is a book of the library: a scan refuses one that got empty.
const furniture = "Eve/Sun/x.m4b"

func (w intake) furnish(t *testing.T) {
	t.Helper()
	testkit.Audio(t, w.library()+"/"+furniture, model.Tags{"ALBUM": {"Sun"}, "ARTIST": {"Eve"}, "ASIN": {"B000000099"}})
	w.scanned(t)
}

// takesBack undoes the newest import and returns its ASIN; "" if there is none, or something
// is in the way.
func (w intake) takesBack(t *testing.T) string {
	t.Helper()
	w.scanned(t)
	all, err := w.changes[novels].List(20)
	must(t, err)
	for _, one := range all {
		if one.State != model.StateApplied || one.Kind != model.ChangeImport {
			continue
		}
		card, err := w.shelves[novels].Books.Get(one.Folder)
		if errors.Is(err, repos.ErrNoBook) {
			continue // it got in with the scan
		}
		must(t, err)
		if _, err := w.changes[novels].Undo(one.ID); err != nil {
			return ""
		}
		w.scanned(t)
		return card.ASIN
	}
	return ""
}

// jumble is an inbox in which the owner moves things about.
type jumble struct {
	*intake
	draw  *rand.Rand
	his   map[string]string // by ASIN: how the book became his
	since map[string]int64  // by ASIN: the newest change by then
	names int
	log   []string

	more      []func(*testing.T) // further steps
	unchapter bool               // no chapters can be read
}

// Whatever the owner does to the folders in between, no book he began with or took back
// comes into the library by itself. With more steps none does that was there before.
func TestAutoNeverUnasked(t *testing.T) {
	var his, took atomic.Int32
	run := func(t *testing.T, seed uint64, more func(*jumble) []func(*testing.T)) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			w := newIntake(t)
			j := jumble{intake: &w, draw: rand.New(rand.NewPCG(174, seed)), his: map[string]string{}, since: map[string]int64{}}
			j.more = more(&j)
			j.play(t)
			his.Add(int32(len(j.his)))
			took.Add(int32(w.taken(t)))
		})
	}
	t.Run("cases", func(t *testing.T) {
		// Without what is kept when the owner begins, these end wrongly.
		for _, seed := range seeds(240, 20, 29, 34, 35, 45) {
			run(t, seed, func(*jumble) []func(*testing.T) { return nil })
		}
	})
	t.Run("more steps", func(t *testing.T) {
		// In these a typed ASIN comes back from the library.
		for _, seed := range seeds(240, 20, 46, 60) {
			run(t, seed, func(j *jumble) []func(*testing.T) {
				return []func(*testing.T){j.copies, j.types, j.stores, j.stores, j.returns, j.returns, j.unchapters, j.unreads, j.readOnly, j.spoils}
			})
		}
	})
	t.Logf("%d books of the owner, %d changes", his.Load(), took.Load())
	if his.Load() == 0 || took.Load() == 0 {
		t.Error("the cases prove little")
	}
}

func (j *jumble) play(t *testing.T) {
	t.Helper()
	j.opens(t)
	j.furnish(t)
	for i := range 4 {
		one := invent(j.draw, i)
		files := [][]string{{"1.mp3"}, {"1.mp3", "2.mp3", "3.mp3"}, {"CD1/1.mp3", "CD2/1.mp3"}}[j.draw.IntN(3)]
		for _, file := range files {
			testkit.Audio(t, j.path(fmt.Sprintf("%s%s/%s", newShelf, one.asin, file)), one.tags())
		}
	}
	j.pass(t)
	steps := []func(*testing.T){j.begins, j.begins, j.takes, j.looks, j.looks, j.renames, j.deepens, j.raises, j.swaps, j.hides, j.changes, j.restarts, j.joins, j.joins, j.splits, j.adds}
	steps = append(steps, j.more...)
	for range 10 {
		steps[j.draw.IntN(len(steps))](t)
	}
	j.unchapter = false
	j.UseChapters(noChapters{})
	for range 3 {
		j.looks(t)
	}
}

func (j *jumble) opens(t *testing.T) {
	t.Helper()
	answers := &shop{same: true, book: audibleFog}
	answers.book.Length = 0
	j.serve(t, answers)
	j.scanned(t)
}

func (j *jumble) looks(t *testing.T) {
	t.Helper()
	j.watched(t)
	j.scanned(t)
	changes, err := j.intake.changes[novels].List(100)
	must(t, err)
	for _, one := range changes {
		if one.Kind != model.ChangeImport || one.State != model.StateApplied {
			continue
		}
		card, err := j.shelves[novels].Books.Get(one.Folder)
		if errors.Is(err, repos.ErrNoBook) {
			continue // the next look
		}
		must(t, err)
		if how := j.his[card.ASIN]; how != "" && one.ID > j.since[card.ASIN] {
			t.Fatalf("%s was %s and got in after %q", card.ASIN, how, j.log)
		}
	}
	j.log = append(j.log, "look")
}

func (j *jumble) begins(t *testing.T) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	if len(all) == 0 {
		return
	}
	one := all[j.draw.IntN(len(all))]
	if err := j.Save(one.Folder, Edits{FieldYear: begunYear}); err != nil {
		return // it is no book as it lies there
	}
	for _, file := range one.Files[:one.Audio] {
		if file.Said != nil && file.Said.ASIN != "" {
			j.owns(t, file.Said.ASIN, "begun")
		}
	}
	j.log = append(j.log, "begin "+one.Folder)
}

// owns notes a book as his. A part of it may have come in before.
func (j *jumble) owns(t *testing.T, asin, how string) {
	t.Helper()
	newest, err := j.intake.changes[novels].List(1)
	must(t, err)
	j.his[asin] = how
	if len(newest) > 0 {
		j.since[asin] = newest[0].ID
	}
}

func (j *jumble) takes(t *testing.T) {
	t.Helper()
	if asin := j.takesBack(t); asin != "" {
		j.owns(t, asin, "taken back")
		j.log = append(j.log, "take back "+asin)
	}
}

// folder is one that holds a book, at whatever depth; "" if there is none.
func (j *jumble) folder(t *testing.T) string {
	t.Helper()
	must(t, os.MkdirAll(j.path(newShelf), 0o755)) // Kontor removes it with the last book
	var all []string
	must(t, fs.WalkDir(os.DirFS(j.path(newShelf)), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			book := path.Dir(name)
			if IsDisc(path.Base(book)) {
				book = path.Dir(book)
			}
			all = append(all, book)
		}
		return err
	}))
	all = slices.Compact(slices.DeleteFunc(all, func(name string) bool { return name == "." }))
	if len(all) == 0 {
		return ""
	}
	return all[j.draw.IntN(len(all))]
}

func (j *jumble) moves(t *testing.T, from, to string) {
	t.Helper()
	must(t, os.MkdirAll(path.Dir(j.path(newShelf+to)), 0o755))
	must(t, os.Rename(j.path(newShelf+from), j.path(newShelf+to)))
	j.log = append(j.log, from+" to "+to)
}

func (j *jumble) name() string { j.names++; return "x" + strconv.Itoa(j.names) }

func (j *jumble) renames(t *testing.T) {
	if one := j.folder(t); one != "" {
		j.moves(t, one, path.Join(path.Dir(one), j.name()))
	}
}

func (j *jumble) deepens(t *testing.T) {
	if one := j.folder(t); one != "" {
		j.moves(t, one, path.Join(j.name(), path.Base(one)))
	}
}

func (j *jumble) raises(t *testing.T) {
	if one := j.folder(t); path.Dir(one) != "." {
		j.moves(t, one, j.name())
		_ = os.Remove(j.path(newShelf + path.Dir(one))) // if nothing else is in it
	}
}

func (j *jumble) swaps(t *testing.T) {
	one, other := j.folder(t), j.folder(t)
	if one == other || strings.HasPrefix(one+"/", other+"/") || strings.HasPrefix(other+"/", one+"/") {
		return
	}
	aside := j.name()
	j.moves(t, one, aside)
	j.moves(t, other, one)
	j.moves(t, aside, other)
}

// joins puts a book into another, as a disc.
func (j *jumble) joins(t *testing.T) {
	one, other := j.folder(t), j.folder(t)
	if one != other && !strings.HasPrefix(one+"/", other+"/") && !strings.HasPrefix(other+"/", one+"/") {
		j.moves(t, one, other+"/CD9"+strings.TrimPrefix(j.name(), "x")) // none has so many
	}
}

// splits takes a disc or a file out of a book.
func (j *jumble) splits(t *testing.T) {
	one := j.folder(t)
	if one == "" {
		return
	}
	inside, err := os.ReadDir(j.path(newShelf + one))
	must(t, err)
	if len(inside) < 2 {
		return
	}
	part := inside[j.draw.IntN(len(inside))]
	if part.IsDir() {
		j.moves(t, one+"/"+part.Name(), j.name())
		return
	}
	j.moves(t, one+"/"+part.Name(), j.name()+"/"+part.Name())
}

// adds lays more files of a book beside those it has.
func (j *jumble) adds(t *testing.T) {
	one := j.folder(t)
	if one == "" {
		return
	}
	found, err := scan.Read(j.folders[novels], model.Place{Root: model.RootInbox, Rel: newShelf + one}, j.sound(t, one))
	must(t, err)
	if len(found.Tracks) == 0 {
		return // on discs
	}
	for range 1 + j.draw.IntN(4) {
		testkit.Audio(t, j.path(newShelf+one+"/"+j.name()+".mp3"), found.Tracks[0].Tags)
	}
	j.log = append(j.log, "add to "+one)
}

func (j *jumble) sound(t *testing.T, folder string) (out []model.File) {
	t.Helper()
	inside, err := os.ReadDir(j.path(newShelf + folder))
	must(t, err)
	for _, one := range inside {
		if !one.IsDir() {
			return []model.File{{Name: one.Name()}}
		}
	}
	return nil
}

func (j *jumble) hides(t *testing.T) {
	folders := []string{hides["its library"], hides["the inbox"]}
	one := j.folder(t)
	if one != "" {
		folders = append(folders, newShelf+one)
	}
	folder := folders[j.draw.IntN(len(folders))]
	show := j.hide(t, folder)
	j.log = append(j.log, "hide "+folder)
	j.looks(t)
	show()
}

// changes alters one of several files.
func (j *jumble) changes(t *testing.T) {
	one := j.folder(t)
	if one == "" {
		return
	}
	for _, names := range [][]string{{"1.mp3", "2.mp3"}, {"CD1/1.mp3", "CD2/1.mp3"}} {
		_, first := os.Stat(j.path(newShelf + one + "/" + names[0]))
		if _, second := os.Stat(j.path(newShelf + one + "/" + names[1])); first != nil || second != nil {
			continue
		}
		found, err := scan.Read(j.folders[novels], model.Place{Root: model.RootInbox, Rel: newShelf + one}, []model.File{{Name: names[0]}})
		must(t, err)
		tags := found.Tracks[0].Tags
		tags["TITLE"] = []string{strings.Repeat("new", 1+j.draw.IntN(40))}
		testkit.Audio(t, j.path(newShelf+one+"/"+names[0]), tags)
		j.log = append(j.log, "change "+one)
		j.looks(t)
	}
}

func (j *jumble) restarts(t *testing.T) {
	j.restart(t)
	j.opens(t)
	j.chapters()
	j.log = append(j.log, "restart")
}

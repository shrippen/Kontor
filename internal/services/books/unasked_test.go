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
		found, err := w.in.Waiting.Marked([]string{"1.mp3", "2.mp3"})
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
	names int
	log   []string
}

// Whatever the owner does to the folders in between, no book he began with or took back
// comes into the library by itself.
func TestAutoNeverUnasked(t *testing.T) {
	var his, took atomic.Int32
	t.Run("cases", func(t *testing.T) {
		// Each fault built in so far shows in the first ten.
		for _, seed := range seeds(240, 20) {
			t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
				t.Parallel()
				w := newIntake(t)
				j := jumble{intake: &w, draw: rand.New(rand.NewPCG(174, seed)), his: map[string]string{}}
				j.play(t)
				his.Add(int32(len(j.his)))
				took.Add(int32(w.taken(t)))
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
	steps := []func(*testing.T){j.begins, j.begins, j.takes, j.looks, j.looks, j.renames, j.deepens, j.raises, j.swaps, j.hides, j.changes, j.restarts}
	for range 9 {
		steps[j.draw.IntN(len(steps))](t)
	}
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
	cards, err := j.shelves[novels].Books.Cards()
	must(t, err)
	for _, card := range cards {
		if how := j.his[card.ASIN]; how != "" {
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
			j.his[file.Said.ASIN] = "begun"
		}
	}
	j.log = append(j.log, "begin "+one.Folder)
}

func (j *jumble) takes(t *testing.T) {
	t.Helper()
	if asin := j.takesBack(t); asin != "" {
		j.his[asin] = "taken back"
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
		if _, err := os.Stat(j.path(newShelf + one + "/" + names[1])); err != nil {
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
	j.log = append(j.log, "restart")
}

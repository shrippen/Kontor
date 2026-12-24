package books

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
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

// texted has a run save the texts of all books anew that need it.
func (w intake) texted(t *testing.T) {
	t.Helper()
	w.rescan(t)
	must(t, w.AskTexts(novels, w.picks(t)))
	for w.in.Fixes.Busy(askFix, novels) {
		time.Sleep(time.Millisecond)
	}
	w.rescan(t)
}

func (w intake) steps(t *testing.T, want ...string) {
	t.Helper()
	for _, one := range want {
		run, outcome, _ := strings.Cut(one, ": ")
		id, err := strconv.ParseInt(run, 10, 64)
		must(t, err)
		if got := w.back(t, id); got != outcome {
			t.Errorf("run %s: %s, want %s", run, got, outcome)
		}
	}
}

// Changes of another book in the same folder hold nothing, however the books came there
// and went: taken back in their order, each goes whose files are as they were.
func TestBackOtherBooks(t *testing.T) {
	const old = "M\xfcller"
	t.Run("a text", func(t *testing.T) {
		w := sound(t, map[string]audio{"Ann/Rain/p.m4b": {"Sun", "Ann"}, "Ann/x/q.m4b": {"Rain", "Ann"}})
		write(t, w.annPath("Rain/desc.txt"), old)
		before := testkit.Tree(t, w.library())
		w.texted(t)
		w.inTurn(t, [][]string{{"Ann/Rain"}, {"Ann/x"}})
		must(t, os.RemoveAll(w.annPath("Rain")))
		w.steps(t, "3: 0 of 1, Rain gone", "2: 1 of 1", "1: 1 of 1")
		for _, name := range []string{"Rain/p.m4b", "Rain/desc.txt"} {
			if testkit.Tree(t, w.library())[w.annPath(name)] != before[w.annPath(name)] {
				t.Errorf("%s is not as before", name)
			}
		}
	})
	t.Run("a book by hand", func(t *testing.T) {
		w := sound(t, map[string]audio{"Ann/x/a.m4b": {"Rain", "Ann"}})
		w.inTurn(t, [][]string{{"Ann/x"}})
		tagged := func(name, album string) {
			testkit.Audio(t, w.annPath(name), model.Tags{"ALBUM": {album}, "ARTIST": {"Ann"}})
			w.rescan(t)
		}
		tagged("Rain/Rain.m4b", "Sun")
		w.inTurn(t, [][]string{{"Ann/Rain"}})
		tagged("Rain/b.m4b", "Snow")
		w.inTurn(t, [][]string{{"Ann/Rain"}})
		must(t, os.RemoveAll(w.annPath("Snow")))
		// The tags are back as they were, too.
		w.steps(t, "3: 0 of 1, Snow gone", "2: 1 of 1", "1: 0 of 1, Rain since")
		testkit.Audio(t, w.annPath("Rain/Rain.m4b"), model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Ann"}})
		w.steps(t, "1: 1 of 1")
	})
}

// What took the files is named, though another book was in the folder before.
func TestBackTellsLater(t *testing.T) {
	w := sound(t, map[string]audio{"Ann/x/a.m4b": {"Fog", "Ann"}})
	w.inTurn(t, [][]string{{"Ann/x"}})
	w.move(t, "Ann/Fog", "Ann/Sea")
	testkit.Audio(t, w.annPath("y/b.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "GENRE": {"B"}})
	w.move(t, "Ann/y", "Ann/Fog")
	must(t, os.RemoveAll(w.annPath("Fog")))
	if _, err := w.changes[novels].Undo(2); err != nil {
		t.Fatal(err)
	}
	last := w.move(t, "Ann/Fog", "Ann/New")
	if got := w.back(t, 1); got != "0 of 1, Fog later" {
		t.Error(got)
	}
	if now, err := w.Fixing(novels); err != nil || now.Skipped[0].Later != last {
		t.Errorf("%+v %v, want change %d", now, err, last)
	}
}

// move is a change of its own that moves the book of one file from one folder to another.
func (w intake) move(t *testing.T, from, to string) int64 {
	t.Helper()
	files, err := scan.Every(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: from})
	must(t, err)
	audio, held := "", []plan.Held{}
	for _, name := range files {
		sum, err := scan.Sum(filepath.Join(w.library(), from, name))
		must(t, err)
		if held = append(held, plan.Held{Name: name, Sum: sum}); scan.Music(name) {
			audio = name
		}
	}
	planned, err := plan.Move(plan.Relocation{Title: "Fog", From: from, To: to, M4B: audio, Name: path.Base(to) + ".m4b", Held: held})
	must(t, err)
	planned, err = w.changes[novels].Preview(planned, model.OriginOwner)
	must(t, err)
	must(t, w.changes[novels].Apply(planned.ID))
	return planned.ID
}

// An import whose preview is older than the move, but which was done after it, is named.
// The one that brought the moved book itself is not.
func TestBackOldPreview(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	testkit.Audio(t, w.library()+"/Ann Lee/a.m4b", model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	w.rescan(t)
	w.holding(t)()
	fog := w.planned(t, fogFolder, fogBook)
	w.inTurn(t, [][]string{{"Ann Lee"}})
	stand, err := w.Back(novels, 1)
	must(t, err)
	if got := w.newer(t, stand); got != 0 {
		t.Errorf("only planned: %d", got)
	}
	w.stored(t, fog)
	if got := w.newer(t, stand); got != fog.Change.ID || got > stand[0].ID {
		t.Errorf("%d, want %d", got, fog.Change.ID)
	}

	own := w.move(t, fog.Change.Folder, "Ann Lee/New")
	made, err := w.changes[novels].Get(own)
	must(t, err)
	if got := w.newer(t, []model.Change{made}); got != 0 {
		t.Errorf("of the book itself: %d", got)
	}
}

// A change that took another book from the same place is not named, though that has a file
// of the same name, or even the same cover.
func TestBackTellsNoOther(t *testing.T) {
	const cover = "one picture for both"
	for name, lose := range map[string]func(t *testing.T, w intake){
		"renamed": func(t *testing.T, w intake) { must(t, os.Rename(w.annPath("Fog"), w.annPath("Mine"))) },
		"deleted": func(t *testing.T, w intake) { must(t, os.RemoveAll(w.annPath("Fog"))) },
	} {
		t.Run(name, func(t *testing.T) {
			w := sound(t, map[string]audio{"Ann/x/a.m4b": {"Fog", "Ann"}})
			write(t, w.annPath("x/cover.jpg"), cover)
			write(t, w.annPath("x/desc.txt"), "of Fog")
			w.rescan(t)
			w.inTurn(t, [][]string{{"Ann/x"}})
			lose(t, w)
			testkit.Audio(t, w.annPath("Fog/Fog.m4b"), model.Tags{"ALBUM": {"Sun"}, "ARTIST": {"Ann"}})
			write(t, w.annPath("Fog/cover.jpg"), cover)
			write(t, w.annPath("Fog/desc.txt"), "of Sun")
			w.move(t, "Ann/Fog", "Ann/Sun")
			if got := w.back(t, 1); got != "0 of 1, Fog gone" {
				t.Error(got)
			}
		})
	}
}

// A later run that wrote the same text anew did not take it: undoing that would not help.
func TestBackTellsNoWriter(t *testing.T) {
	const old = "M\xfcller"
	for want, lose := range map[string]func(t *testing.T, text string){
		"0 of 1, Fog since": func(t *testing.T, text string) { write(t, text, "by hand") },
		"0 of 1, Fog gone":  func(t *testing.T, text string) { must(t, os.Remove(text)) },
	} {
		t.Run(want, func(t *testing.T) {
			w := sound(t, map[string]audio{"Ann/Fog/Fog.m4b": {"Fog", "Ann"}})
			text := w.annPath("Fog/desc.txt")
			write(t, text, old)
			w.texted(t)
			write(t, text, old) // another program puts the old one back
			w.texted(t)
			lose(t, text)
			if got := w.back(t, 1); got != want {
				t.Error(got)
			}
		})
	}
}

// A cover alone tells nothing, though a later change took one like it from that place.
func TestBackTellsNoCover(t *testing.T) {
	const cover = "one picture for both"
	w := sound(t, map[string]audio{"Ann/x/a.m4b": {"Fog", "Ann"}})
	write(t, w.annPath("x/cover.jpg"), cover)
	w.rescan(t)
	w.inTurn(t, [][]string{{"Ann/x"}})
	must(t, os.Rename(w.annPath("Fog"), w.annPath("Mine")))
	testkit.Audio(t, w.annPath("Fog/Fog.m4b"), model.Tags{"ALBUM": {"Sun"}, "ARTIST": {"Ann"}})
	write(t, w.annPath("Fog/cover.jpg"), cover)
	w.move(t, "Ann/Fog", "Ann/Sun")
	must(t, os.Rename(w.annPath("Mine"), w.annPath("Fog")))
	must(t, os.Remove(w.annPath("Fog/cover.jpg")))
	if got := w.back(t, 1); got != "0 of 1, Fog gone" {
		t.Error(got)
	}
}

// A change that took one of two audio files is not named: the other one is gone anyway.
func TestBackTellsNoPart(t *testing.T) {
	w := sound(t, map[string]audio{"Ann/x/CD1/1.mp3": {"Fog", "Ann"}, "Ann/x/CD2/1.mp3": {"Fog", "Ann"}})
	w.inTurn(t, [][]string{{"Ann/x"}})
	must(t, os.RemoveAll(w.annPath("Fog/CD2")))
	w.move(t, "Ann/Fog", "Ann/Sun")
	if got := w.back(t, 1); got != "0 of 1, Fog gone" {
		t.Error(got)
	}
}

// A text that lies behind a link now is as it was: the link is the reason, and named.
func TestBackTextLinked(t *testing.T) {
	for _, linked := range []string{"Ann", "Ann/Fog"} {
		t.Run(linked, func(t *testing.T) {
			w := sound(t, map[string]audio{"Ann/Fog/Fog.m4b": {"Fog", "Ann"}})
			write(t, w.annPath("Fog/desc.txt"), "M\xfcller")
			w.texted(t)
			at := filepath.Join(w.library(), linked)
			must(t, os.Rename(at, at+" Lee"))
			must(t, os.Symlink(at+" Lee", at))
			if got := w.back(t, 1); got != "0 of 1, Fog over" {
				t.Error(got)
			}
			if now, err := w.Fixing(novels); err != nil || !slices.Equal(now.Skipped[0].Files, []string{linked}) {
				t.Errorf("%+v %v", now, err)
			}
			must(t, os.Remove(at))
			must(t, os.Rename(at+" Lee", at))
			w.steps(t, "1: 1 of 1")
		})
	}
}

// An import whose book was moved on since has nothing to do with the place any more, and
// could not go back first.
func TestBackMovedImport(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	w.holding(t)()
	fog := w.planned(t, fogFolder, fogBook)
	w.stored(t, fog)
	home := fog.Change.Folder
	w.move(t, home, "Ann Lee/New")
	testkit.Audio(t, filepath.Join(w.library(), home, "b.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	made, err := w.changes[novels].Get(w.move(t, home, "Bob/Sea"))
	must(t, err)
	if got := w.newer(t, []model.Change{made}); got != 0 {
		t.Errorf("change %d, want none", got)
	}
}

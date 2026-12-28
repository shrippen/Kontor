package bookcare

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// wrong is a library with these books, folder below "Ann" → title, each with a
// desc.txt; read, and its runs wait for begin.
func wrong(t *testing.T, titles map[string]string) (w intake, begin func()) {
	t.Helper()
	w = newIntake(t)
	for folder, title := range titles {
		testkit.Audio(t, w.annPath(folder+"/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
		write(t, w.annPath(folder+"/desc.txt"), "Of "+title)
	}
	w.rescan(t)
	return w, w.holding(t)
}

// moves are the picks for all books that can be moved, and what each would
// do; stays names the others with the reasons.
func (w intake) moves(t *testing.T) (picks []Pick, moves, stays string) {
	t.Helper()
	if !w.in.Fixes.Serving() {
		t.Fatal("nothing can be changed")
	}
	fixes, left := w.offers(t)
	for _, fix := range fixes {
		picks = append(picks, fix.Pick)
		moves += strings.TrimSpace(filepath.Base(fix.Folder)+" → "+filepath.Base(fix.Want)+" "+fix.M4B) + ", "
	}
	for _, one := range left {
		stays += one.Folder + " " + string(one.Why) + ", "
	}
	return picks, moves, stays
}

func (w intake) library() string { return w.folders[novels][model.RootLibrary] }

// undone takes back all changes of the library, which are n, the newest first.
func (w intake) undone(t *testing.T, n int) {
	t.Helper()
	done, err := w.changes[novels].List(9)
	if err != nil || len(done) != n {
		t.Fatal(done, err)
	}
	for _, one := range done {
		if _, err := w.changes[novels].Undo(one.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// The picked books go where the rules want them, with all that is theirs, and
// the m4b by its new name. The catalogue knows it before the next scan; undone,
// all is as before.
func TestMoveBooks(t *testing.T) {
	w, begin := wrong(t, map[string]string{"[Fog]": "Fog", "Sea 1": "Sea", "Good": "Good"})
	begin()
	write(t, w.annPath("[Fog]/Extras/.old/map.pdf"), "a map")
	write(t, w.annPath("[Fog]/._a.m4b"), "a Mac was here")
	for _, name := range []string{"CD1/1.mp3", "CD2/1.mp3"} {
		testkit.Audio(t, w.annPath("Discs/"+name), model.Tags{"ALBUM": {"Many"}, "ARTIST": {"Ann"}})
	}
	w.rescan(t)
	before := testkit.Tree(t, w.library())

	picks, moves, stays := w.moves(t)
	if moves != "Discs → Many, Sea 1 → Sea a.m4b, [Fog] → Fog a.m4b, " || stays != "" {
		t.Fatalf("%s|%s", moves, stays)
	}
	if err := w.AskFolders(novels, []Pick{picks[0], picks[2]}); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "2 of 2" {
		t.Error(got)
	}
	names, err := scan.Every(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: "Ann"})
	if want := []string{"Fog/._a.m4b", "Fog/Extras/.old/map.pdf", "Fog/Fog.m4b", "Fog/desc.txt", "Good/a.m4b", "Good/desc.txt", "Many/CD1/1.mp3", "Many/CD2/1.mp3", "Sea 1/a.m4b", "Sea 1/desc.txt"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("%v %q", err, names)
	}
	if got := book(t, w.Service, "Ann/Fog"); got.Title != "Fog" {
		t.Errorf("%+v", got)
	}
	w.rescan(t)
	if _, moves, stays := w.moves(t); moves != "Sea 1 → Sea a.m4b, " || stays != "" || w.Partial(novels) {
		t.Errorf("after a scan: %s|%s", moves, stays)
	}

	w.undone(t, 2)
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// Whose place is not surely known or free stays, and so does what is not
// surely one book.
func TestMoveBooksLeft(t *testing.T) {
	w, _ := wrong(t, map[string]string{
		"Fog": "Sea", "Sea": "Fog", // each has the place of the other
		"x": "One", "y": "One", // two of one
		"Outer": "Big", "Outer/Inner": "Small",
		"Broken": "B", "Two": "Pair",
	})
	testkit.Audio(t, filepath.Join(w.library(), "Bob/x/a.m4b"), model.Tags{"ALBUM": {"Lone"}})
	testkit.Audio(t, filepath.Join(w.library(), "Bob/y/a.m4b"), model.Tags{"ARTIST": {"Bob"}})
	testkit.Audio(t, filepath.Join(w.library(), "Cid/a.m4b"), model.Tags{"ALBUM": {"Deep"}, "ARTIST": {"Cid"}})
	testkit.Audio(t, w.annPath("Two/b.mp3"), model.Tags{"ALBUM": {"Pair"}, "ARTIST": {"Ann"}})
	write(t, w.annPath("Broken/b.m4a"), "no sound")
	w.rescan(t)
	_, moves, stays := w.moves(t)
	if want := "Ann/Broken unread, Ann/Fog taken, Ann/Outer holds, Ann/Sea taken, Ann/Two several, Ann/x taken, Ann/y taken, Bob/x author, Bob/y place, Cid holds, "; moves != "Inner → Small a.m4b, " || stays != want {
		t.Errorf("%s|\n%s\n%s", moves, stays, want)
	}

	// Before all is read nobody knows whose the places are.
	w.tended[novels].partial = func() bool { return true }
	if _, moves, stays := w.moves(t); moves != "" || strings.Count(stays, " coming, ") != 11 {
		t.Errorf("%s|%s", moves, stays)
	}
}

// A file the catalogue does not list counts too: with a name that is not
// UTF-8, its book stays.
func TestMoveBooksName(t *testing.T) {
	w, begin := wrong(t, map[string]string{"[Fog]": "Fog"})
	begin()
	write(t, w.annPath("[Fog]/Extras/.old/m\xffp.pdf"), "a map")
	picks, moves, stays := w.moves(t)
	if len(picks) != 1 || stays != "" {
		t.Fatalf("%s|%s", moves, stays)
	}
	before := testkit.Tree(t, w.library())
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 1, [Fog] name" {
		t.Error(got)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("moved: %v", got)
	}
}

// A book that wants the place of one that moves away goes in the next run: in
// this one its place was not free when the owner looked.
func TestMoveBooksChain(t *testing.T) {
	w, begin := wrong(t, map[string]string{"Old": "Fog", "Fog": "Sea"})
	begin()
	for i, want := range []string{"Fog → Sea a.m4b, |Ann/Old taken, ", "Old → Fog a.m4b, |", "|"} {
		picks, moves, stays := w.moves(t)
		if moves+"|"+stays != want {
			t.Fatalf("run %d: %s|%s", i, moves, stays)
		}
		if len(picks) == 0 {
			break
		}
		if err := w.AskFolders(novels, picks); err != nil {
			t.Fatal(err)
		}
		if got := w.ended(t); got != "1 of 1" {
			t.Fatal(got)
		}
	}
	if text, err := os.ReadFile(w.annPath("Fog/desc.txt")); err != nil || string(text) != "Of Fog" {
		t.Errorf("%q %v", text, err)
	}
}

// While the job waits, the disk goes on: what is not as shown stays where it
// is, with the reason, and holds up no other book.
func TestMoveBooksChanged(t *testing.T) {
	w, begin := wrong(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C", "[D]": "D", "[E]": "E", "[G]": "G", "[H]": "H"})
	picks, _, _ := w.moves(t)
	picks[6].Seen = "of an older page"
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	write(t, w.annPath("[A]/new.pdf"), "goes along")
	testkit.Audio(t, w.annPath("[B]/CD9/x.mp3"), model.Tags{"ALBUM": {"Another"}})
	write(t, w.annPath("[D]/desc.txt"), "other")
	testkit.Audio(t, w.annPath("[E]/a.m4b"), model.Tags{"ALBUM": {"New"}, "ARTIST": {"Ann"}})
	write(t, w.annPath("[G]/"+model.OwnPrefix+"x"), "half")
	if err := os.Symlink("a.m4b", w.annPath("[C]/link.m4b")); err != nil {
		t.Fatal(err)
	}
	begin()
	if got := w.ended(t); got != "1 of 7, [H] changed, [B] changed, [C] link, [D] changed, [E] changed, [G] failed" {
		t.Error(got)
	}
	if _, err := os.Stat(w.annPath("A/new.pdf")); err != nil {
		t.Error(err)
	}
	for _, folder := range []string{"[B]", "[C]", "[D]", "[E]", "[G]", "[H]"} {
		if _, err := os.Stat(w.annPath(folder + "/a.m4b")); err != nil {
			t.Error(err)
		}
	}
}

// Files of no book where a book belongs are not mixed with its own.
func TestMoveBooksFull(t *testing.T) {
	w := sound(t, map[string]audio{"x/a.m4b": {"Fog", "Ann"}})
	picks, _, _ := w.moves(t)
	write(t, w.annPath("Fog/map.pdf"), "late")
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 1, x full" {
		t.Error(got)
	}
	if now, err := w.Fixing(novels); err != nil || now.Skipped[0].Want != "Ann/Fog" {
		t.Errorf("%+v %v", now, err)
	}
}

// A preview of the inbox that wants into a folder a book was moved to is not
// carried out, and the waiting book stays whole.
func TestMoveBooksBeforeStore(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	waiting := w.planned(t, fogFolder, fogBook)
	inbox := w.tree(t, novels, model.RootInbox)
	testkit.Audio(t, filepath.Join(w.library(), "Ann Lee/x/a.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann Lee"}, "COMPOSER": {"Bob Ray"}, "DATE": {"2020"}})
	w.rescan(t)
	begin := w.holding(t)
	begin()
	picks, moves, _ := w.moves(t)
	if err := w.AskFolders(novels, picks); err != nil || moves != "x → "+filepath.Base(waiting.Change.Folder)+" a.m4b, " {
		t.Fatal(moves, err)
	}
	if got := w.ended(t); got != "1 of 1" {
		t.Fatal(got)
	}
	if err := w.AskStore(fogFolder, waiting.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if now := w.arrival(t, fogFolder); !errors.Is(now.Failed, change.ErrTaken) {
		t.Errorf("%v", now.Failed)
	}
	if got := w.tree(t, novels, model.RootInbox); !maps.Equal(got, inbox) {
		t.Errorf("the inbox changed: %v", got)
	}
}

// The guard for what comes in from the inbox stops no move, however many files the
// book has or name different albums, nor the repair of one that a crash cut short.
func TestMoveCrash(t *testing.T) {
	const files = 3
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range files {
			w := sound(t, map[string]audio{"Ann/x/CD1/1.mp3": {"Fog (CD 1)", "Ann"}, "Ann/x/CD2/1.mp3": {"Fog (CD 2)", "Ann"}}, "Ann/x/desc.txt")
			fixes, _ := w.offers(t)
			w.use(novels, &testkit.Failing{Writer: apply.New(w.folders[novels], apply.Writable), Folders: w.folders[novels], At: at, How: how})
			w.restart(t)
			dies(t, func() { _ = w.tended[novels].move(t.Context(), 1, fixes[0]) })

			w.use(novels, apply.New(w.folders[novels], apply.Writable))
			w.restart(t)
			if err := w.changes[novels].Repair(); err != nil {
				t.Fatalf("crash %d at %d: %v", how, at, err)
			}
			names, err := scan.Every(w.folders[novels], model.Place{Root: model.RootLibrary, Rel: fixes[0].Want})
			if err != nil || len(names) != files {
				t.Errorf("crash %d at %d: %q %v", how, at, names, err)
			}
			w.undone(t, 1)
			if _, err := os.Stat(w.annPath("x/CD2/1.mp3")); err != nil {
				t.Error(err)
			}
		}
	}
}

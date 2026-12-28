package bookcare

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/testkit"
)

// movedAll moves the books of a library in one run, whose number is 1.
func movedAll(t *testing.T, titles map[string]string) (w intake, before map[string]string) {
	t.Helper()
	return movedWith(t, titles, "")
}

// movedWith is movedAll with one more file, "" for none.
func movedWith(t *testing.T, titles map[string]string, extra string) (w intake, before map[string]string) {
	t.Helper()
	w, begin := wrong(t, titles)
	if extra != "" {
		must(t, w.loose(extra))
		w.rescan(t)
	}
	begin()
	before = testkit.Tree(t, w.library())
	picks, _, _ := w.moves(t)
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); !strings.HasSuffix(got, "of "+string(rune('0'+len(titles)))) {
		t.Fatal(got)
	}
	return w, before
}

// back asks for run and says what became of it.
func (w intake) back(t *testing.T, run int64) string {
	t.Helper()
	if err := w.AskBack(novels, run); err != nil {
		t.Fatal(err)
	}
	return w.ended(t)
}

// A run is taken back as a whole, by its number alone: the program may have
// been started anew, and other runs stay.
func TestBackRun(t *testing.T) {
	w, begin := wrong(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C"})
	begin()
	for _, name := range []string{"[A]", "[B]"} {
		write(t, w.annPath(name+"/desc.txt"), "M\xfcller")
	}
	w.rescan(t)
	before := testkit.Tree(t, w.library())
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	texts := w.ended(t)
	between := testkit.Tree(t, w.library())
	w.rescan(t)
	picks, _, _ := w.moves(t)
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	if moves := w.ended(t); texts != "2 of 2" || moves != "3 of 3" {
		t.Fatal(texts, moves)
	}

	w.restart(t)
	w.holding(t)()
	if got := w.back(t, 2); got != "3 of 3" {
		t.Error(got)
	}
	if now, err := w.Fixing(novels); err != nil || !now.Back || now.Run != 2 || !now.Stale {
		t.Errorf("%+v %v", now, err)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, between) {
		t.Errorf("not only the moves: %v", got)
	}
	if err := w.AskBack(novels, 2); !errors.Is(err, ErrNoneBack) {
		t.Errorf("once more: %v", err)
	}
	if got := w.back(t, 1); got != "2 of 2" {
		t.Error(got)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
}

// hindered is a library whose run 1 moved the books A to E. Run 2 wrote B
// since, somebody changed C, and a file lies where D came from. stand are the
// changes of run 1.
func hindered(t *testing.T) (w intake, stand []model.Change) {
	t.Helper()
	w, begin := wrong(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C", "[D]": "D", "[E]": "E"})
	write(t, w.annPath("[B]/desc.txt"), "M\xfcller")
	w.rescan(t)
	begin()
	picks, _, _ := w.moves(t)
	must(t, w.AskFolders(novels, picks))
	if got := w.ended(t); got != "5 of 5" {
		t.Fatal(got)
	}
	stand, err := w.Back(novels, 1)
	if err != nil || len(stand) != 5 || stand[0].Folder != "Ann/E" || stand[4].Folder != "Ann/A" {
		t.Fatalf("%+v %v", stand, err)
	}
	w.rescan(t)
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "1 of 1" {
		t.Fatal(got)
	}
	write(t, w.annPath("C/desc.txt"), "by hand")
	write(t, w.annPath("[D]/new.txt"), "in the way")
	w.restart(t)
	return w, stand
}

// The newest goes first. What cannot be taken back stays with the reason and
// holds up no other; what the owner undid meanwhile is no failure.
func TestBackRunLeft(t *testing.T) {
	w, stand := hindered(t)
	begin := w.holding(t)
	if err := w.AskBack(novels, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.changes[novels].Undo(stand[0].ID); err != nil {
		t.Fatal(err)
	}
	begin()
	if got := w.ended(t); got != "2 of 5, D old, C since, B later" {
		t.Error(got)
	}
	now, err := w.Fixing(novels)
	if err != nil || len(now.Skipped) != 3 || now.Skipped[2].Change != stand[3].ID {
		t.Errorf("%+v %v", now, err)
	}
}

// With the reasons gone, the rest follows.
func TestBackRunRest(t *testing.T) {
	w, _ := hindered(t)
	w.holding(t)()
	if got := w.back(t, 1); got != "2 of 5, D old, C since, B later" {
		t.Error(got)
	}
	if got := w.back(t, 2); got != "1 of 1" {
		t.Error(got)
	}
	if err := os.Remove(w.annPath("[D]/new.txt")); err != nil {
		t.Fatal(err)
	}
	if got := w.back(t, 1); got != "2 of 3, C since" {
		t.Error(got)
	}
}

// Without the old text in the trash there is nothing to put back.
func TestBackRunTrash(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc"})
	begin()
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	w.ended(t)
	if err := os.RemoveAll(w.folders[novels][model.RootTrash]); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(w.folders[novels][model.RootTrash], 0o755); err != nil {
		t.Fatal(err)
	}
	if got := w.back(t, 1); got != "0 of 1, A trash" {
		t.Error(got)
	}
}

// One run at a time, of whatever kind; it ends between two books, and what is
// left can be asked for again. Read-only there is none.
func TestBackRunStop(t *testing.T) {
	w, before := movedAll(t, map[string]string{"[A]": "A", "[B]": "B"})
	w.restart(t)
	if stand, err := w.Back(novels, 1); err != nil || len(stand) != 0 {
		t.Errorf("read-only: %v %v", stand, err)
	}
	if err := w.AskBack(novels, 1); !errors.Is(err, books.ErrReadOnly) {
		t.Error(err)
	}

	begin := w.holding(t)
	if err := w.AskBack(novels, 1); err != nil {
		t.Fatal(err)
	}
	if stand, err := w.Back(novels, 1); err != nil || len(stand) != 0 {
		t.Errorf("while it runs: %v %v", stand, err)
	}
	if err := w.AskBack(novels, 1); !errors.Is(err, books.ErrNotNow) {
		t.Errorf("pressed twice: %v", err)
	}
	w.StopFix(novels)
	begin()
	if got := w.ended(t); got != "0 of 2" {
		t.Error(got)
	}
	if err := w.AskBack(plays, 1); !errors.Is(err, ErrNoneBack) {
		t.Errorf("the run of another library: %v", err)
	}
	if err := w.AskBack(novels, 0); !errors.Is(err, ErrNoneBack) {
		t.Errorf("no run: %v", err)
	}
	if got := w.back(t, 1); got != "2 of 2" {
		t.Error(got)
	}
	if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
}

// The program dies at any step of taking a run back, whichever book it is at: the
// guard for the inbox stops neither the repair nor the rest.
func TestBackRunCrash(t *testing.T) {
	const steps = 4 // two of each book
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range steps {
			w, before := movedAll(t, map[string]string{"[A]": "A", "[B]": "B"})
			stand, err := w.changes[novels].OfRun(1)
			if err != nil {
				t.Fatal(err)
			}
			folders := w.folders[novels]
			w.use(novels, &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: at, How: how})
			w.restart(t)
			lib := w.tended[novels]
			dies(t, func() { lib.fixAll(t.Context(), lib.backTasks(stand)) })

			w.use(novels, apply.New(folders, apply.Writable))
			w.restart(t)
			w.holding(t)()
			if err := w.changes[novels].Repair(); err != nil {
				t.Fatal(err)
			}
			if left, err := w.Back(novels, 1); err != nil || len(left) > 0 && w.back(t, 1) != fmt.Sprintf("%d of %[1]d", len(left)) {
				t.Errorf("crash %d at %d: %v", how, at, err)
			}
			if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
				t.Errorf("crash %d at %d: %v", how, at, got)
			}
			if _, err := os.Stat(w.annPath("A")); err == nil {
				t.Errorf("crash %d at %d: the new folder is left", how, at)
			}
		}
	}
}

// What came to be since a run moved [A] to A, what is told of it, and what the
// advice makes the owner do. want ends in "| <book in the way>". No put: nothing helps.
var since = map[string]struct {
	do, put func(w intake) error
	want    string
	extra   string // a file of the book from the start
	stale   bool   // the catalogue has another folder for the book, as after the undo of a move
}{
	"retagged": {do: func(w intake) error {
		return os.WriteFile(w.annPath("A/A.m4b"), []byte("other tags"), 0o644)
	}, want: "A since Ann/A/A.m4b |"},
	"moved by hand": {do: func(w intake) error { return os.Rename(w.annPath("A"), w.annPath("Mine")) },
		put: func(w intake) error { return os.Rename(w.annPath("Mine"), w.annPath("A")) }, want: "A gone Ann/A/A.m4b Ann/A/desc.txt |"},
	"a file renamed": {do: func(w intake) error { return os.Rename(w.annPath("A/A.m4b"), w.annPath("A/b.m4b")) },
		put: func(w intake) error { return os.Rename(w.annPath("A/b.m4b"), w.annPath("A/A.m4b")) }, want: "A gone Ann/A/A.m4b |"},
	"new files": {do: func(w intake) error {
		return errors.Join(os.WriteFile(w.annPath("A/metadata.json"), nil, 0o644), os.WriteFile(w.annPath("A/.DS_Store"), nil, 0o644))
	}, put: func(w intake) error {
		return errors.Join(os.Remove(w.annPath("A/metadata.json")), os.Remove(w.annPath("A/.DS_Store")))
	}, want: "A new Ann/A/.DS_Store Ann/A/metadata.json |"},
	"a new link": {do: func(w intake) error { return os.Symlink("nowhere", w.annPath("A/l")) },
		put: func(w intake) error { return os.Remove(w.annPath("A/l")) }, want: "A new Ann/A/l |"},
	"a book in it": {do: func(w intake) error {
		return errors.Join(os.Rename(w.annPath("Other"), w.annPath("A/Other")), os.WriteFile(w.annPath("A/loose.pdf"), nil, 0o644))
	}, put: func(w intake) error {
		return errors.Join(os.Rename(w.annPath("A/Other"), w.annPath("Other")), os.Remove(w.annPath("A/loose.pdf")))
	}, want: "A new Ann/A/loose.pdf | Ann/A/Other"},
	"files in the old place": {do: func(w intake) error {
		return errors.Join(os.MkdirAll(w.annPath("[A]/x"), 0o755), os.WriteFile(w.annPath("[A]/x/y.pdf"), nil, 0o644))
	}, put: func(w intake) error { return os.Remove(w.annPath("[A]/x/y.pdf")) }, want: "A old Ann/[A]/x/y.pdf |"},
	"a book in the old place": {do: func(w intake) error { return os.Rename(w.annPath("Other"), w.annPath("[A]")) },
		want: "A old  | Ann/[A]"},
	"a link for the old place": {do: func(w intake) error { return os.Symlink("Other", w.annPath("[A]")) },
		put: func(w intake) error { return os.Remove(w.annPath("[A]")) }, want: "A old Ann/[A] |"},
	"a file for the old place": {do: func(w intake) error { return os.WriteFile(w.annPath("[A]"), nil, 0o644) },
		put: func(w intake) error { return os.Remove(w.annPath("[A]")) }, want: "A old Ann/[A] |"},
	"a shut folder": {do: func(w intake) error { return os.Mkdir(w.annPath("A/in"), 0) },
		put: func(w intake) error { return os.Chmod(w.annPath("A/in"), 0o755) }, want: "A shut Ann/A/in |"},
	"two books in it": {do: func(w intake) error {
		return errors.Join(os.Rename(w.annPath("Other"), w.annPath("A/P")), os.MkdirAll(w.annPath("A/Q/CD1"), 0o755), os.WriteFile(w.annPath("A/Q/CD1/1.mp3"), nil, 0o644))
	}, put: func(w intake) error {
		return errors.Join(os.Rename(w.annPath("A/P"), w.annPath("P")), os.Rename(w.annPath("A/Q"), w.annPath("Q")))
	}, want: "A new  | Ann/A/P Ann/A/Q"},
	"audio beside a file of it": {do: func(w intake) error { return w.loose("A/extras/b.m4b") }, extra: "[A]/extras/map.pdf",
		put: func(w intake) error { return os.Remove(w.annPath("A/extras/b.m4b")) }, want: "A new Ann/A/extras/b.m4b |"},
	"loose audio, files in the old place": {do: func(w intake) error { return w.loose("[A]/x.pdf", "../l.m4b") },
		put: func(w intake) error { return os.Remove(w.annPath("[A]/x.pdf")) }, want: "A old Ann/[A]/x.pdf |"},
	"loose audio of the author, files in the old place": {do: func(w intake) error { return w.loose("[A]/x.pdf", "l.m4b") },
		put: func(w intake) error { return os.Remove(w.annPath("[A]/x.pdf")) }, want: "A old Ann/[A]/x.pdf |"},
	"loose audio, new files": {do: func(w intake) error { return w.loose("A/metadata.json", "../l.m4b") }, stale: true,
		put: func(w intake) error { return os.Remove(w.annPath("A/metadata.json")) }, want: "A new Ann/A/metadata.json |"},
	"loose audio of the author, new files": {do: func(w intake) error { return w.loose("A/metadata.json", "l.m4b") }, stale: true,
		put: func(w intake) error { return os.Remove(w.annPath("A/metadata.json")) }, want: "A new Ann/A/metadata.json |"},
	"nothing": {do: func(intake) error { return nil }},
}

// loose puts empty files into the library, by their paths below the author.
func (w intake) loose(names ...string) (err error) {
	for _, name := range names {
		err = errors.Join(err, os.MkdirAll(path.Dir(w.annPath(name)), 0o755), os.WriteFile(w.annPath(name), nil, 0o644))
	}
	return err
}

// holdsAll makes sure a folder has all it had before, whatever came since.
func holdsAll(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	tree := testkit.Tree(t, dir)
	for file, sum := range before {
		if tree[file] != sum {
			t.Errorf("%s is not as before", file)
		}
	}
}

// One book of a run that cannot go back is told with all files that are why, the
// other goes; with the advice followed, it goes too.
func TestBackSince(t *testing.T) {
	for name, c := range since {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(c.want, " shut ") && os.Geteuid() == 0 && !unprivileged() {
				t.Skip("root opens everything")
			}
			w, before := movedWith(t, map[string]string{"[A]": "A", "[B]": "B"}, c.extra)
			testkit.Audio(t, w.annPath("Other/a.m4b"), model.Tags{"ALBUM": {"Other"}, "ARTIST": {"Ann"}})
			write(t, w.annPath("Other/desc.txt"), "x")
			must(t, c.do(w))
			if !strings.Contains(c.want, " shut ") {
				w.rescan(t)
			}
			t.Cleanup(func() { _ = os.Chmod(w.annPath("A/in"), 0o755) })
			if c.stale {
				must(t, w.Library(novels).Books.Move("Ann/A", "Ann/New"))
			}

			w.back(t, 1)
			now, err := w.Fixing(novels)
			if c.want == "" {
				if err != nil || now.Done != 2 {
					t.Errorf("%+v %v", now, err)
				}
				return
			}
			if err != nil || now.Done != 1 || len(now.Skipped) != 1 {
				t.Fatalf("%+v %v", now, err)
			}
			if got := toldBack(now.Skipped[0]); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
			if c.put == nil {
				return
			}
			must(t, c.put(w))
			if got := w.back(t, 1); got != "1 of 1" {
				t.Error("the advice did not help:", got)
			}
			holdsAll(t, w.library(), before)
		})
	}
}

// A run after it holds a book the owner tagged anew before. That run did not take the
// files as the first left them, so it is not named: without it they would not fit either.
// What the owner undid by himself is not counted.
func TestBackTwoRuns(t *testing.T) {
	w, _ := movedAll(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C"})
	testkit.Audio(t, w.annPath("A/A.m4b"), model.Tags{"ALBUM": {"New"}, "ARTIST": {"Ann"}})
	w.rescan(t)
	picks, _, _ := w.moves(t)
	must(t, w.AskFolders(novels, picks))
	if got := w.ended(t); got != "1 of 1" {
		t.Fatal(got)
	}
	stand, err := w.Back(novels, 2)
	if err != nil || len(stand) != 1 || stand[0].Folder != "Ann/New" {
		t.Fatalf("%+v %v", stand, err)
	}
	if _, err := w.changes[novels].Undo(3); err != nil {
		t.Fatal(err)
	}

	if got := w.back(t, 1); got != "1 of 2, A gone" {
		t.Error(got)
	}
	if got := w.back(t, 2); got != "1 of 1" {
		t.Error(got)
	}
	if got := w.back(t, 1); got != "0 of 1, A since" {
		t.Error(got) // the owner tagged it by hand
	}
}

// A run is taken back while a scan reads: what it saw is old then, and nothing is
// offered until the next one.
func TestBackWhileScanning(t *testing.T) {
	w, before := movedAll(t, map[string]string{"[A]": "A", "[B]": "B"})
	_, err := w.Scan(t.Context(), novels, func(look func() error) error {
		err := look()
		if got := w.back(t, 1); got != "2 of 2" {
			t.Error(got)
		}
		return err
	})
	if now, get := w.Fixing(novels); get != nil || !now.Stale {
		t.Errorf("%+v %v, scan: %v", now, get, err)
	}
	w.rescan(t)
	if picks, _, _ := w.moves(t); len(picks) != 2 || !maps.Equal(testkit.Tree(t, w.library()), before) {
		t.Errorf("%v", picks)
	}
}

// Moves need no trash: it may be gone altogether.
func TestBackNoTrash(t *testing.T) {
	w, before := movedAll(t, map[string]string{"[A]": "A", "[B]": "B"})
	must(t, os.RemoveAll(w.folders[novels][model.RootTrash]))
	if got := w.back(t, 1); got != "2 of 2" || !maps.Equal(testkit.Tree(t, w.library()), before) {
		now, _ := w.Fixing(novels)
		t.Errorf("%s %+v", got, now)
	}
}

// toldBack is "folder why files | books in the way".
func toldBack(one FixSkip) string {
	return strings.TrimSpace(path.Base(one.Folder) + " " + string(one.Why) + " " + strings.Join(one.Files, " ") + " | " + strings.Join(one.By, " "))
}

// What stands where a folder above the old place was is named.
func TestBackWay(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(w intake) error
		want string
	}{
		"a file":            {func(w intake) error { return w.loose("S") }, "A over Ann/S |"},
		"a dead link":       {func(w intake) error { return os.Symlink("nowhere", w.annPath("S")) }, "A over Ann/S |"},
		"a link to a book":  {func(w intake) error { return os.Symlink("[B]", w.annPath("S")) }, "A over Ann/S |"},
		"a link elsewhere":  {func(w intake) error { return os.Symlink(t.TempDir(), w.annPath("S")) }, "A over Ann/S |"},
		"a file, new files": {func(w intake) error { return w.loose("S", "A/x.pdf") }, "A new Ann/A/x.pdf |"},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := movedAll(t, map[string]string{"S/[A]": "A", "[B]": "B"})
			must(t, c.do(w))
			w.back(t, 1)
			now, err := w.Fixing(novels)
			if err != nil || now.Done != 1 || len(now.Skipped) != 1 || toldBack(now.Skipped[0]) != c.want {
				t.Fatalf("%+v %v", now, err)
			}
			if strings.Contains(c.want, " new ") {
				return
			}
			must(t, os.Rename(w.annPath("S"), w.annPath("S2")))
			if got := w.back(t, 1); got != "1 of 1" {
				t.Error("the advice did not help:", got)
			}
		})
	}
}

// Run 1 moved [P] out of a folder that run 2 gave to another book. Run 2 had better go
// back first, which is said. If it does not, [P] lies in that book, and is offered to
// move out again.
func TestBackInside(t *testing.T) {
	w, begin := wrong(t, map[string]string{"Box/[P]": "P"})
	begin()
	before := testkit.Tree(t, w.library())
	picks, _, _ := w.moves(t)
	must(t, w.AskFolders(novels, picks))
	w.ended(t)
	testkit.Audio(t, w.annPath("x/a.m4b"), model.Tags{"ALBUM": {"Box"}, "ARTIST": {"Ann"}})
	w.rescan(t)
	picks, _, _ = w.moves(t)
	must(t, w.AskFolders(novels, picks))
	if got := w.ended(t); got != "1 of 1" {
		t.Fatal(got)
	}

	stand, err := w.Back(novels, 1)
	if err != nil || w.newer(t, stand) != 2 {
		t.Errorf("%+v %v", stand, err)
	}
	if got := w.back(t, 1); got != "1 of 1" {
		t.Fatal(got)
	}
	if got := w.back(t, 2); got != "0 of 1, Box new" {
		t.Error(got)
	}

	w.rescan(t)
	picks, moves, _ := w.moves(t)
	must(t, w.AskFolders(novels, picks))
	if got := w.ended(t); got != "1 of 1" {
		t.Error(moves, got)
	}
	for _, run := range []int64{2, 3} { // now in any order
		if got := w.back(t, run); got != "1 of 1" {
			t.Errorf("run %d: %s", run, got)
		}
	}
	must(t, os.RemoveAll(w.annPath("x")))
	holdsAll(t, w.library(), before)
}

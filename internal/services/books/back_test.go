package books

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// movedAll moves the books of a library in one run, whose number is 1.
func movedAll(t *testing.T, titles map[string]string) (w intake, before map[string]string) {
	t.Helper()
	w, begin := wrong(t, titles)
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
	w, _ = movedAll(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C", "[D]": "D", "[E]": "E"})
	stand, err := w.Back(novels, 1)
	if err != nil || len(stand) != 5 || stand[0].Folder != "Ann/E" || stand[4].Folder != "Ann/A" {
		t.Fatalf("%+v %v", stand, err)
	}
	write(t, w.annPath("B/desc.txt"), "M\xfcller")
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
	if got := w.back(t, 1); got != "1 of 3, C since, B since" {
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
	if err := w.AskBack(novels, 1); !errors.Is(err, ErrReadOnly) {
		t.Error(err)
	}

	begin := w.holding(t)
	if err := w.AskBack(novels, 1); err != nil {
		t.Fatal(err)
	}
	if stand, err := w.Back(novels, 1); err != nil || len(stand) != 0 {
		t.Errorf("while it runs: %v %v", stand, err)
	}
	if err := w.AskBack(novels, 1); !errors.Is(err, ErrNotNow) {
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

// The program dies at a step of taking a book back: the next order repairs
// that first and takes all back.
func TestBackRunCrash(t *testing.T) {
	for _, how := range []testkit.FailHow{testkit.FailCrashBefore, testkit.FailCrashHalf, testkit.FailCrashAfter} {
		for at := range 2 {
			w, before := movedAll(t, map[string]string{"[A]": "A", "[B]": "B"})
			folders := w.folders[novels]
			w.use(novels, &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: at, How: how})
			w.restart(t)
			dies(t, func() { _ = w.shelves[novels].takeBack(2) })

			w.use(novels, apply.New(folders, apply.Writable))
			w.restart(t)
			w.holding(t)()
			if err := w.changes[novels].Repair(); err != nil {
				t.Fatal(err)
			}
			w.back(t, 1)
			if got := testkit.Tree(t, w.library()); !maps.Equal(got, before) {
				t.Errorf("crash %d at %d: %v", how, at, got)
			}
			if _, err := os.Stat(filepath.Join(w.library(), "Ann/A")); err == nil {
				t.Errorf("crash %d at %d: the new folder is left", how, at)
			}
		}
	}
}

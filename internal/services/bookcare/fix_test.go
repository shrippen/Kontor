package bookcare

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/originals"
	"kontor/internal/testkit"
)

// fixable is an intake whose library has these books, title → desc.txt, read,
// and whose runs wait until begin is called.
func fixable(t *testing.T, texts map[string]string) (w intake, begin func()) {
	t.Helper()
	w = newIntake(t)
	for title, text := range texts {
		testkit.Audio(t, w.annPath(title+"/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
		write(t, w.annPath(title+"/desc.txt"), text)
	}
	w.rescan(t)
	return w, w.holding(t)
}

// holding serves the runs, which wait until begin is called.
func (w intake) holding(t *testing.T) (begin func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done }) // else a job still writes where the test clears away
	held := make(chan struct{})
	hold := func(ctx context.Context) error {
		select {
		case <-held:
		case <-ctx.Done():
		}
		return nil
	}
	if err := w.in.Fixes.Add(jobs.Job{Kind: "test", Run: hold}); err != nil {
		t.Fatal(err)
	}
	go func() { w.in.Fixes.Serve(ctx); close(done) }()
	for !w.in.Fixes.Serving() {
		time.Sleep(time.Millisecond)
	}
	return func() { close(held) }
}

// fixed waits for the run as AwaitFix does, but looks more often than twice a second.
func (w intake) fixed() {
	for w.in.Fixes.Busy(askFix, novels) {
		time.Sleep(time.Millisecond)
	}
}

// ended waits for the run and says what became of it.
func (w intake) ended(t *testing.T) string {
	t.Helper()
	w.fixed()
	now, err := w.Fixing(novels)
	if err != nil || now.Running {
		t.Fatalf("%+v %v", now, err)
	}
	out := fmt.Sprintf("%d of %d", now.Done, now.Total)
	for _, one := range now.Skipped {
		out += fmt.Sprintf(", %s %s", filepath.Base(one.Folder), one.Why)
	}
	return out
}

func (w intake) picks(t *testing.T) []Pick {
	t.Helper()
	fixes, _, can, err := w.Texts(novels)
	if err != nil || !can {
		t.Fatal(can, err)
	}
	var out []Pick
	for _, fix := range fixes {
		out = append(out, fix.Pick)
	}
	return out
}

// left names the books that are not offered, with the reasons.
func (w intake) left(t *testing.T) (out string) {
	t.Helper()
	_, left, _, err := w.Texts(novels)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range left {
		out += filepath.Base(one.Folder) + " " + string(one.Why) + ", "
	}
	return out
}

// Each picked text is a change of its own; undone, each file is the old one.
func TestFixTexts(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "M\xfcller\r\n", "B": "N\x00\xfc\x00", "C": "K\xe4se", "D": "Müller"})
	begin()
	before := testkit.Tree(t, w.folders[novels][model.RootLibrary])
	picks := w.picks(t)
	if len(picks) != 3 {
		t.Fatalf("%+v", picks)
	}
	if err := w.AskTexts(novels, picks[:2]); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "2 of 2" {
		t.Error(got)
	}
	for title, want := range map[string]string{"A": "Müller\r\n", "B": "Nü", "C": "K\xe4se", "D": "Müller"} {
		if got, err := os.ReadFile(w.annPath(title + "/desc.txt")); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", title, got, err)
		}
	}

	// The catalogue learns it from the next scan.
	if now, _ := w.Fixing(novels); !now.Stale {
		t.Error("the catalogue knows already")
	}
	w.rescan(t)
	if now, _ := w.Fixing(novels); now.Stale || len(w.picks(t)) != 1 {
		t.Errorf("%+v, still to do %+v", now, w.picks(t))
	}

	done, err := w.changes[novels].List(9)
	if err != nil || len(done) != 2 {
		t.Fatal(done, err)
	}
	for _, one := range done {
		if _, err := w.changes[novels].Undo(one.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := testkit.Tree(t, w.folders[novels][model.RootLibrary]); !maps.Equal(got, before) {
		t.Errorf("after undo: %v", got)
	}
}

// What is not as the page showed it is left alone, and holds up no other book.
func TestFixTextsChanged(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc", "B": "\xfc", "C": "\xfc", "D": "\xfc", "E": "\xfc", "F": "\xfc"})
	picks := w.picks(t)
	picks[4].Seen = "of an older page"
	if err := w.AskTexts(novels, append(picks, Pick{Folder: "../elsewhere"}, picks[3])); err != nil {
		t.Fatal(err)
	}

	// While the job waits.
	write(t, w.annPath("A/desc.txt"), "\xe4\xe4")
	if err := errors.Join(os.RemoveAll(w.annPath("B")), os.Rename(w.annPath("C/desc.txt"), w.annPath("C/x")), os.Symlink("x", w.annPath("C/desc.txt")), os.RemoveAll(w.annPath("F"))); err != nil {
		t.Fatal(err)
	}
	begin()
	if got := w.ended(t); got != "1 of 7, elsewhere changed, E changed, A changed, B changed, C link, F changed" {
		t.Error(got)
	}
	if got, _ := os.ReadFile(w.annPath("A/desc.txt")); string(got) != "\xe4\xe4" {
		t.Errorf("%q", got)
	}
}

// Some cannot be done, and the page says which before anything is asked.
func TestFixTextsLeft(t *testing.T) {
	w, _ := fixable(t, map[string]string{"A": "\xfc", "B": "\x81\xfc", "C": "\xfc", "D": "\xfc", "E": "\xfc" + string(make([]byte, scan.MaxText)), "F": "K\xe4se, Müller"})
	write(t, w.annPath("C/DESC.TXT"), "\xfc")
	write(t, w.annPath("D/b.m4b"), "no sound")
	w.rescan(t)
	if got := w.left(t); got != "B unclear, C twice, D unread, E long, F unclear, " || len(w.picks(t)) != 1 {
		t.Error(got)
	}
}

// The text of a book whose folder cannot move is saved too (owner, #125): it
// names no author, its tags tell no place, or that place is another's. No
// folder moves for it.
func TestFixTextsUnmoved(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc", "B": "\xfc", "C": "\xfc", "D": "\xfc"})
	testkit.Audio(t, w.annPath("B/a.m4b"), model.Tags{"ALBUM": {"B"}})
	testkit.Audio(t, w.annPath("C/a.m4b"), model.Tags{"ARTIST": {"Ann"}})
	testkit.Audio(t, w.annPath("x/a.m4b"), model.Tags{"ALBUM": {"D"}, "ARTIST": {"Ann"}})
	w.rescan(t)
	picks := w.picks(t)
	if got := w.left(t); got != "" || len(picks) != 4 {
		t.Fatalf("left %q, offered %+v", got, picks)
	}

	// Tags that change while the run waits do not matter to a text.
	if err := w.AskTexts(novels, picks); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, w.annPath("A/a.m4b"), model.Tags{"ALBUM": {"Other"}})
	begin()
	if got := w.ended(t); got != "4 of 4" {
		t.Error(got)
	}
	for _, title := range []string{"A", "B", "C", "D"} {
		if got, err := os.ReadFile(w.annPath(title + "/desc.txt")); err != nil || string(got) != "ü" {
			t.Errorf("%s: %q %v", title, got, err)
		}
	}
}

// Before all is read nobody knows whose the places are, nor, in a catalogue
// older than that, whether the tags name an author.
func TestFixTextsComing(t *testing.T) {
	w, _ := fixable(t, map[string]string{"A": "\xfc", "B": "\xfc"})
	old := book(t, w.Service, "Ann/A")
	old.AuthorFrom, old.TitleFrom = "", ""
	if err := w.Library(novels).Books.Put(old); err != nil {
		t.Fatal(err)
	}
	if got := w.left(t); got != "A coming, " {
		t.Error(got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	if _, err := w.Scan(ctx, novels, func(look func() error) error { defer cancel(); return look() }); err == nil || !w.Partial(novels) {
		t.Errorf("whole though A is not read again: %v", err)
	}
	if got := w.left(t); got != "A coming, B coming, " {
		t.Error(got)
	}
	w.rescan(t)
	if got := w.left(t); got != "" || w.Partial(novels) {
		t.Error(got)
	}
}

// One run at a time; it ends between two books when asked.
func TestFixTextsStop(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc"})
	picks := w.picks(t)
	if err := w.AskTexts(novels, nil); !errors.Is(err, ErrNonePicked) {
		t.Error(err)
	}
	if err := w.AskTexts(novels, picks); err != nil {
		t.Fatal(err)
	}
	if err := w.AskTexts(novels, picks); !errors.Is(err, books.ErrNotNow) {
		t.Errorf("pressed twice: %v", err)
	}
	w.StopFix(novels)
	begin()
	if got := w.ended(t); got != "0 of 1" {
		t.Error(got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	lib := w.tended[novels]
	lib.fixAll(ctx, []task{{pick: picks[0], do: func(ctx context.Context) error { return w.fixText(ctx, lib, 1, picks[0]) }}})
	if got := w.ended(t); got != "0 of 1" {
		t.Errorf("stopped as it ran: %s", got)
	}
}

// Once the library is not the known one, no other book is tried; read-only,
// none is asked for.
func TestFixTextsUnwritable(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc", "B": "\xfc"})
	begin()
	picks := w.picks(t)
	if err := os.Remove(filepath.Join(w.folders[novels][model.RootLibrary], scan.MarkName)); err != nil {
		t.Fatal(err)
	}
	if err := w.AskTexts(novels, picks); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 2" {
		t.Error(got)
	}
	if now, _ := w.Fixing(novels); now.Err == "" {
		t.Error("no reason")
	}

	w.use(novels, apply.New(w.folders[novels], apply.ReadOnly))
	w.restart(t)
	if err := w.AskTexts(novels, picks); !errors.Is(err, books.ErrReadOnly) {
		t.Error(err)
	}
}

// What stands in the way of one book is told.
func TestSkipped(t *testing.T) {
	if got := skipped("A", fmt.Errorf("x: %w", change.ErrUnfinished)); got.Why != fixOpen {
		t.Errorf("%+v", got)
	}
	if got := skipped("A", errors.New("disk full")); got.Why != fixFailed || got.Err != "disk full" {
		t.Errorf("%+v", got)
	}
}

// A library nobody can write in ends the run at once, and leaves no change
// behind that was never carried out.
func TestFixTextsNoRights(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc", "B": "\xfc"})
	begin()
	picks := w.picks(t)
	// Where every write starts, also for root: a folder of that name.
	if err := os.Mkdir(filepath.Join(w.folders[novels][model.RootLibrary], model.OwnPrefix+"probe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := w.AskTexts(novels, picks); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 2" {
		t.Error(got)
	}
	if now, _ := w.Fixing(novels); now.Err == "" {
		t.Error("no reason")
	}
	if left, err := w.changes[novels].Get(1); err == nil {
		t.Errorf("a change is left: %+v", left)
	}
}

// A scan that looked at the folders before the run does not know what it did.
func TestFixTextsDuringScan(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc"})
	begin()
	picks := w.picks(t)
	during := func(look func() error) error {
		err := look()
		if err := w.AskTexts(novels, picks); err != nil {
			t.Error(err)
		}
		w.AwaitFix(t.Context(), novels)
		return err
	}
	if _, err := w.Scan(t.Context(), novels, during); err != nil {
		t.Fatal(err)
	}
	if now, _ := w.Fixing(novels); now.Done != 1 || !now.Stale {
		t.Errorf("%+v", now)
	}
	w.rescan(t)
	if now, _ := w.Fixing(novels); now.Stale {
		t.Error("the next scan has not seen it")
	}
}

// A run that begins while a scan reads a folder still unknown waits for it.
func TestFixTextsMidScan(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc"})
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, w.annPath("B/a.m4b"), model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}})
	during := func(look func() error) error {
		err := look()
		begin()
		time.Sleep(100 * time.Millisecond) // the run begins before B is read
		return err
	}
	if _, err := w.Scan(t.Context(), novels, during); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "1 of 1" {
		t.Error(got)
	}
}

// A library that takes no writes any more after the wait gets no change that
// stays planned.
func TestFixTextsWaitNoRights(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc"})
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, w.annPath("B/a.m4b"), model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}})
	during := func(look func() error) error {
		err := look()
		begin()
		time.Sleep(100 * time.Millisecond) // the run waits
		if err := os.Mkdir(filepath.Join(w.folders[novels][model.RootLibrary], model.OwnPrefix+"probe"), 0o755); err != nil {
			t.Error(err)
		}
		return err
	}
	if _, err := w.Scan(t.Context(), novels, during); err != nil {
		t.Fatal(err)
	}
	if got := w.ended(t); got != "0 of 1" {
		t.Error(got)
	}
	if now, _ := w.Fixing(novels); now.Err == "" {
		t.Error("no reason")
	}
	if left, err := w.changes[novels].Get(1); err == nil {
		t.Errorf("a change is left: %+v", left)
	}
}

// After a restart a run of books gets no number of one over originals.
func TestFixNumberRestart(t *testing.T) {
	w := many(t)
	w.serve()
	const before, originals = 6, 7
	for name, made := range map[string]model.Change{
		novels: {Kind: model.ChangeShelve, Folder: "library:x", State: model.StateApplied, Run: before},
		dramas: {Kind: model.ChangeShelve, Folder: "backup:x", State: model.StateApplied, Run: originals},
	} {
		if _, err := w.logs[name].Add(made); err != nil {
			t.Fatal(err)
		}
	}

	w.care = New(w.s.shelves, w.s.Service) // nothing but the history knows of the runs
	if err := w.care.AskTexts(novels, []Pick{{Folder: "gone"}}); err != nil {
		t.Fatal(err)
	}
	fix, err := w.care.Fixing(novels)
	if err != nil || fix.Run <= originals {
		t.Error(fix.Run, err)
	}
}

// Ordered again from an old page, a run that changes nothing does not make the
// catalogue know what the one before it did.
func TestFixTextsStale(t *testing.T) {
	w, begin := fixable(t, map[string]string{"A": "\xfc", "B": "\xe4"})
	begin()
	picks := w.picks(t)[:1]
	for i, want := range []string{"1 of 1", "0 of 1, A changed"} {
		if err := w.AskTexts(novels, picks); err != nil {
			t.Fatal(err)
		}
		if got := w.ended(t); got != want {
			t.Errorf("run %d: %s", i, got)
		}
		if now, err := w.Fixing(novels); err != nil || !now.Stale {
			t.Errorf("run %d: %+v %v", i, now, err)
		}
	}
	w.rescan(t)
	if now, err := w.Fixing(novels); err != nil || now.Stale {
		t.Errorf("after a scan: %+v %v", now, err)
	}
}

// A run that puts books right is under way, and the check beside it is stopped
// while it waits: all books are seen to, and no scan was cut short.
func TestCheckStoppedBesideAFixRun(t *testing.T) {
	w, begin := wrong(t, map[string]string{"[A]": "A", "[B]": "B", "[C]": "C"})
	w.folders[novels][model.RootBackup] = t.TempDir()
	w.orig.UseOriginals(repos.NewOriginals(w.db), w.folders[novels])
	checks := jobs.New()
	w.orig.UseDecoder(noDecoder{}, checks)
	serving(t, checks)
	ordered := make(chan struct{}, 9)
	w.orig.UseRescan(func(string) { ordered <- struct{}{} })
	picks, _, _ := w.moves(t)
	if err := w.AskFolders(novels, picks); err != nil {
		t.Fatal(err)
	}
	reader := waiting{make(chan struct{}, 9), make(chan struct{})}
	w.UseChapters(reader)

	// As after a change no scan has seen.
	seen := model.Change{Kind: model.ChangeMove, Folder: "Ann/[A]", State: model.StateApplied, Created: time.Now()}
	_, err := repos.NewChanges(w.db).Of(novels).Add(seen)
	must(t, err)
	must(t, w.orig.AskOriginals())
	select {
	case <-ordered:
	case <-reader.asked: // the check reads itself
	case <-time.After(30 * time.Second):
		t.Fatalf("not waiting: %+v", w.orig.Checking())
	}
	if !w.orig.Checking().Running {
		t.Fatalf("not waiting: %+v", w.orig.Checking())
	}
	w.orig.StopOriginals()
	close(reader.go_)
	drained(t, checks)
	if got := w.orig.Checking(); got.Running || got.Err != "" {
		t.Errorf("run: %+v", got)
	}

	begin()
	if got := w.ended(t); got != "3 of 3" {
		t.Error(got)
	}
	if now, err := w.Progress(novels); err != nil || now.Err != "" {
		t.Errorf("%+v %v", now, err)
	}
}

// noDecoder is there, so that a check may be asked for, and decodes nothing.
type noDecoder struct{ originals.Decoder }

// waiting tells of each file it is asked for and answers once go_ is closed.
type waiting struct{ asked, go_ chan struct{} }

func (w waiting) Chapters(context.Context, string) ([]model.Chapter, error) {
	w.asked <- struct{}{}
	<-w.go_
	return nil, nil
}

package books

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// between runs something before each step of a change, also of one taken back.
type between struct {
	change.Writer
	do func(step int)
	n  int
}

func (b *between) Do(step model.Step) error {
	b.do(b.n)
	b.n++
	return b.Writer.Do(step)
}

// passing has the inbox looked at before each step of the changes of novels.
func (w *intake) passing(t *testing.T, writer change.Writer) {
	w.use(novels, &between{Writer: writer, do: func(int) {
		if err := w.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
			t.Error(err)
		}
	}})
	w.restart(t)
}

// kept makes sure a book waits as it did before its import failed.
func (w intake) kept(t *testing.T, before Arrival, when string) {
	t.Helper()
	found, err := w.Arrival(fogFolder)
	if err != nil {
		t.Errorf("%s: %v", when, err)
		return
	}
	if found.Draft == nil || found.Draft.Title != fogBook.Title || found.Plan != before.Change.ID || len(found.Files) != len(before.Files) {
		t.Errorf("%s: draft %v, plan %d, %d files", when, found.Draft, found.Plan, len(found.Files))
	}
	if len(w.tree(t, novels, model.RootWork)) != 1 {
		t.Errorf("%s: the m4b is gone", when)
	}
}

// A look at the inbox while a book is taken in and taken back sees half a
// folder or none: it leaves the book alone.
func TestPassWhileStoring(t *testing.T) {
	for at := range fogSteps {
		w, fog := failing(t, at, testkit.FailError)
		folders := w.folders[novels]
		w.passing(t, &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: at, How: testkit.FailError})
		if err := w.AskStore(fogFolder, fog.Change.ID); err != nil {
			t.Fatal(err)
		}
		w.idle(t)
		w.pass(t)
		w.kept(t, fog, "failed")
		if found, _ := w.Arrival(fogFolder); !errors.Is(found.Failed, testkit.ErrFail) {
			t.Errorf("at %d: failed %v", at, found.Failed)
		}
	}
}

// Something else lies where an original belongs: the book stays as it is, and
// is free again once the change is taken back.
func TestPassWhileStuck(t *testing.T) {
	const last = fogSteps - 1
	w, fog := failing(t, last, testkit.FailError)
	first := w.path(fogFolder + "/CD1/2.mp3")
	folders := w.folders[novels]
	fails := &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: last, How: testkit.FailError}
	w.use(novels, &between{Writer: fails, do: func(step int) {
		if _, err := os.Stat(first); step == last && err != nil {
			write(t, first, "of someone else")
		}
	}})
	w.restart(t)
	if err := w.AskStore(fogFolder, fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	w.pass(t)
	w.kept(t, fog, "stuck")
	if found := w.arrival(t, fogFolder); found.Open != fog.Change.ID {
		t.Errorf("open %d", found.Open)
	}
	if err := w.AskPreview(fogFolder, typed(fogBook)); !errors.Is(err, ErrNotNow) {
		t.Errorf("a preview over a stuck import: %v", err)
	}

	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	w.passing(t, apply.New(folders, apply.Writable))
	if err := w.changes[novels].Retry(fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	w.kept(t, fog, "taken back")
	if found := w.arrival(t, fogFolder); found.Open != 0 {
		t.Errorf("still open")
	}
}

// The undo brings the files back one by one: the book waits once all are there.
func TestPassWhileUndoing(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	inbox := w.tree(t, novels, model.RootInbox)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	w.stored(t, fog)

	w.use(novels, &between{Writer: apply.New(w.folders[novels], apply.Writable), do: func(step int) {
		if err := w.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
			t.Error(err)
		}
		if found, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
			t.Errorf("step %d: half a book waits: %d files, %v", step, len(found.Files), err)
		}
	}})
	w.restart(t)
	if _, err := w.changes[novels].Undo(fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if found := w.arrival(t, fogFolder); len(found.Files) != len(fog.Files) || !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) {
		t.Errorf("%d files", len(found.Files))
	}
}

// An undo that sticks halfway is told: half a book gets no preview.
func TestPassUndoStuck(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	w.stored(t, fog)
	undo, err := w.changes[novels].Undo(fog.Change.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(w.path(fogFolder + "/CD1/2.mp3")); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewChanges(w.db).Of(novels).SetState(undo.ID, model.StateStuck, "in the way"); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if found := w.arrival(t, fogFolder); found.Open != undo.ID {
		t.Errorf("open %d, want %d", found.Open, undo.ID)
	}
	if err := w.AskPreview(fogFolder, typed(fogBook)); !errors.Is(err, ErrNotNow) {
		t.Errorf("a preview of half a book: %v", err)
	}
}

// What a pass left alone is looked at again once the change is over, though
// nobody writes to the inbox.
func TestWatchCatchesUp(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	changes := repos.NewChanges(w.db).Of(novels)
	if err := changes.SetState(fog.Change.ID, model.StateRunning, ""); err != nil {
		t.Fatal(err)
	}
	write(t, w.path(fogFolder+"/desc.txt"), "It is dark.")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Watch(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(300 * time.Millisecond)
	if n := len(w.arrival(t, fogFolder).Files); n != len(fog.Files) {
		t.Errorf("%d files while it is taken in", n)
	}
	if err := changes.SetState(fog.Change.ID, model.StateFailed, "no"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(4 * time.Second); len(w.arrival(t, fogFolder).Files) == len(fog.Files); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not caught up")
		}
	}
}

// A file of no book is told also while a book below it is taken in.
func TestPassLooseWhileStuck(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	if err := repos.NewChanges(w.db).Of(novels).SetState(fog.Change.ID, model.StateStuck, "in the way"); err != nil {
		t.Fatal(err)
	}
	loose := w.path("auto/Audiobooks/loose.mp3")
	write(t, loose, "x")
	w.pass(t)
	w.arrival(t, "auto/Audiobooks")
	if err := os.Remove(loose); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if _, err := w.Arrival("auto/Audiobooks"); !errors.Is(err, ErrNoBook) {
		t.Errorf("still loose: %v", err)
	}
}

// The cover of the book goes before that of a disc, as on the shelf.
func TestPassCover(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	write(t, w.path(fogFolder+"/CD1/cover.jpg"), string(testkit.Cover(t)))
	w.pass(t)
	if from := w.arrival(t, fogFolder).CoverFrom; from != "cover.jpg" {
		t.Errorf("cover from %s", from)
	}
}

// A name that is not UTF-8 cannot be kept: the preview says which it is.
func TestPreviewBadName(t *testing.T) {
	const bad = "R\xfccken.txt" // Latin-1
	w := newIntake(t)
	testkit.Audio(t, w.path(fogFolder+"/1.m4b"), nil)
	if err := os.WriteFile(w.path(fogFolder+"/"+bad), []byte("x"), 0o644); err != nil {
		t.Skip("the file system wants UTF-8")
	}
	w.pass(t)
	if err := w.AskPreview(fogFolder, typed(fogBook)); err != nil {
		t.Fatal(err)
	}
	w.idle(t)
	if err := w.arrival(t, fogFolder).Failed; err == nil || !strings.Contains(err.Error(), `R\xfccken.txt`) {
		t.Errorf("failed: %v", err)
	}
}

// A hidden file that comes later is told; the preview stays.
func TestPassHidden(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	fog := w.planned(t, fogFolder, fogBook)
	if !slices.Equal(fog.Aside, []string{"CD1/._2.mp3"}) || fog.Unheard != nil {
		t.Errorf("aside %q, unheard %q", fog.Aside, fog.Unheard)
	}
	write(t, w.path(fogFolder+"/.rest/3.mp3"), "x")
	w.pass(t)
	if found := w.arrival(t, fogFolder); !slices.Equal(found.Unheard, []string{".rest/3.mp3"}) || found.Plan != fog.Plan {
		t.Errorf("unheard %q, plan %d", found.Unheard, found.Plan)
	}
}

// Without auto in the inbox the books in preview are listed all the same, as after
// a first upload there (#373). A lane that is missing beside another is a folder
// that is gone: its books are no longer listed, and come back with it.
func TestPassWithoutAuto(t *testing.T) {
	const rain = "preview/Audiobooks/Rain"
	w := newIntake(t)
	w.fog(t)
	w.pass(t)

	auto, away := w.path("auto"), w.path("../away")
	must(t, os.Rename(auto, away))
	testkit.Audio(t, w.path(rain+"/1.mp3"), nil)
	w.pass(t)
	if found, err := w.Arrival(rain); err != nil || found.Audio != 1 {
		t.Errorf("in preview: %d files, %v", found.Audio, err)
	}
	if _, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
		t.Errorf("of the missing auto: %v", err)
	}

	must(t, os.Rename(away, auto))
	w.pass(t)
	if _, err := w.Arrival(fogFolder); err != nil {
		t.Errorf("auto is back: %v", err)
	}
}

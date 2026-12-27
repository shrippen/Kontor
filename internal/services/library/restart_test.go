package library_test

import (
	"context"
	"os"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
)

const keptQueue = "changes"

// rewired is the library wired to a new queue that keeps in the database, as a
// start of the program does. Nothing is served yet.
func (w world) rewired() *jobs.Queue {
	queue := jobs.New()
	queue.Keep(keptQueue, repos.NewJobs(w.db))
	w.library.UseChanges(w.changes, queue)
	return queue
}

// held serves the queue with its worker kept busy, so what is asked only
// waits, and ends the program before it runs.
func held(t *testing.T, queue *jobs.Queue, ask func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	began, done := make(chan struct{}), make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
}

// outlives restarts on what was asked, then once more with the same row, as
// after an end between the work and its removal: applied, and nothing fails.
func (w world) outlives(t *testing.T, id int64) {
	t.Helper()
	journal := repos.NewJobs(w.db)
	kept, err := journal.List(keptQueue)
	if err != nil || len(kept) != 1 {
		t.Fatalf("kept %v %v", kept, err)
	}

	for run := range 2 {
		queue := w.rewired()
		if run == 1 {
			if _, err := journal.Add(keptQueue, kept[0].Kind, kept[0].Key, kept[0].Data); err != nil {
				t.Fatal(err)
			}
		}
		if err := queue.Restore(); err != nil {
			t.Fatal(err)
		}
		drain(t, queue)
		if err := queue.Err(jobs.Kind(kept[0].Kind), kept[0].Key); err != nil {
			t.Errorf("run %d: %v", run, err)
		}
		if done, err := w.changes.Get(id); err != nil || done.State != model.StateApplied {
			t.Errorf("run %d: %s %v", run, done.State, err)
		}
	}
	if left, err := journal.List(keptQueue); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
}

// drain serves the queue until nothing waits.
func drain(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(editWait); len(queue.List()) > 0 || !queue.Serving(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestWriteOutlivesRestart(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Album["ALBUM"] = "Mist"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	planned := w.settled(t).Planned

	queue := w.rewired()
	held(t, queue, func() error { return w.library.AskWrite(editFolder, planned) })
	w.outlives(t, planned)
	if got := w.tags(t, "1.flac")["ALBUM"]; len(got) != 1 || got[0] != "Mist" {
		t.Errorf("album %v", got)
	}
}

// The same for pictures: here a cover the preview would write.
func TestPictureWriteOutlivesRestart(t *testing.T) {
	w := editing(t)
	w.library.UsePictures(library.Pictures{Offers: repos.NewOffers(w.db)})
	planned := w.plannedCover(t)

	queue := w.rewired()
	held(t, queue, func() error {
		return w.library.AskPictureWrite(library.AlbumOwner(editFolder), editFolder, planned)
	})
	w.outlives(t, planned)
	if got, err := os.ReadFile(w.path(editFolder + "/cover.png")); err != nil || string(got) != "png" {
		t.Errorf("%q %v", got, err)
	}
}

// A change that the repair at the start applied: the write that comes back has
// nothing to write, but settles what hangs on it, however often it runs.
func TestRepairedWriteSettles(t *testing.T) {
	w, _ := comparing(t, fogEntry(), settings.Tags{})
	found := w.compared(t, fogID)
	if err := w.library.AskTake(editFolder, found.Stamp, pickAll(found, "TITLE")); err != nil {
		t.Fatal(err)
	}
	planned := w.settled(t).Planned
	queue := w.rewired()
	held(t, queue, func() error { return w.library.AskWrite(editFolder, planned) })
	if err := w.changes.Apply(planned); err != nil {
		t.Fatal(err)
	}

	w.outlives(t, planned)
	if n, err := w.albums.HiddenRevised(); err != nil || n != 1 {
		t.Errorf("%d entries settled, %v", n, err)
	}
}

// The same for pictures: those offered are forgotten.
func TestRepairedPictureWrite(t *testing.T) {
	w := editing(t)
	offers := repos.NewOffers(w.db)
	w.library.UsePictures(library.Pictures{Offers: offers})
	owner := library.AlbumOwner(editFolder)
	if _, err := offers.Add(owner, model.Offer{Sum: "one", Picture: []byte("png"), Thumb: []byte("png")}, time.Now()); err != nil {
		t.Fatal(err)
	}
	planned := w.plannedCover(t)
	queue := w.rewired()
	held(t, queue, func() error { return w.library.AskPictureWrite(owner, editFolder, planned) })
	if err := w.changes.Apply(planned); err != nil {
		t.Fatal(err)
	}

	w.outlives(t, planned)
	if left, err := offers.List(owner); err != nil || len(left) != 0 {
		t.Errorf("offered still: %d, %v", len(left), err)
	}
}

// plannedCover previews writing a cover beside the tracks.
func (w world) plannedCover(t *testing.T) int64 {
	t.Helper()
	cover := model.Place{Root: model.RootLibrary, Rel: editFolder + "/cover.png"}
	swap, err := plan.Swap(plan.Pictures{Title: "Fog", Folder: editFolder, New: []plan.Picture{{Place: cover, Content: "png"}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	planned, err := w.changes.Preview(swap, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned.ID
}

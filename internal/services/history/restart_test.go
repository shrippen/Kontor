package history_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const keptQueue = "changes"

// rewired is the world as a start of the program wires it: its queue keeps in
// the database. Nothing is served yet.
func (w world) rewired() world {
	w.queue = jobs.New()
	w.queue.Keep(keptQueue, repos.NewJobs(w.db))
	w.history = history.New(change.Libraries{model.MusicLibrary: w.changes}, w.log, w.queue)
	return w
}

// held serves the queue with its worker kept busy, so what is asked only
// waits, and ends the program before it runs.
func (w world) held(t *testing.T, ask func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	began, done := make(chan struct{}), make(chan struct{})
	if err := w.queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	go func() { w.queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
}

// outlives restarts on what was asked: it is done. Once more with the same
// row, as after an end between the work and its removal, nothing happens.
func (w world) outlives(t *testing.T, id int64, state model.ChangeState) {
	t.Helper()
	journal := repos.NewJobs(w.db)
	kept, err := journal.List(keptQueue)
	if err != nil || len(kept) != 1 {
		t.Fatalf("kept %v %v", kept, err)
	}

	count := 0
	for run := range 2 {
		next := w.rewired()
		if run == 1 {
			if _, err := journal.Add(keptQueue, kept[0].Kind, kept[0].Key, kept[0].Data); err != nil {
				t.Fatal(err)
			}
		}
		if err := next.queue.Restore(); err != nil {
			t.Fatal(err)
		}
		next.serving(t)
		next.until(t, func() bool { return len(next.queue.List()) == 0 })

		if err := next.queue.Err(jobs.Kind(kept[0].Kind), kept[0].Key); err != nil {
			t.Errorf("run %d: %v", run, err)
		}
		changes, err := w.log.List(100)
		if err != nil || run == 1 && len(changes) != count {
			t.Errorf("run %d: %d changes, then %d; %v", run, count, len(changes), err)
		}
		count = len(changes)
	}
	if got := w.entry(t, id); got.State != state {
		t.Errorf("state %s, want %s", got.State, state)
	}
	if left, err := journal.List(keptQueue); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
}

func TestUndoOutlivesRestart(t *testing.T) {
	w := newWorld(t)
	c := w.imported(t)
	w = w.rewired()
	w.held(t, func() error { return w.history.AskUndo(c.ID) })

	w.outlives(t, c.ID, model.StateUndone)
	if got := w.library(t); len(got) > 1 {
		t.Errorf("library %v", got)
	}
}

func TestRetryOutlivesRestart(t *testing.T) {
	w := newWorld(t)
	c := w.planned(t)
	failing := &testkit.Failing{Writer: apply.New(w.folders, apply.Writable), Folders: w.folders, At: 1, How: testkit.FailCrashBefore}
	func() {
		defer func() { _ = recover() }()
		_ = w.service(failing).Apply(c.ID)
	}()
	odd := filepath.Join(w.folders[model.RootLibrary], c.Steps[0].To.Rel)
	testkit.Audio(t, odd, model.Tags{"TITLE": {"someone else's"}})
	if err := w.changes.Repair(); err == nil {
		t.Fatal("repair worked")
	}

	w = w.rewired()
	w.held(t, func() error { return w.history.AskRetry(c.ID) })
	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	// Not repaired at this start: the job does it.
	w.outlives(t, c.ID, model.StateFailed)
}

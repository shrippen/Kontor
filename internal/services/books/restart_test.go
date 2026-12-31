package books

import (
	"context"
	"errors"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// keeping is the program as it starts, its queues keeping their jobs in the
// database and not served yet.
func (w *intake) keeping(t *testing.T) (joins, fixes *jobs.Queue) {
	t.Helper()
	w.restart(t)
	journal := repos.NewJobs(w.db)
	joins, fixes = jobs.New(), jobs.New()
	joins.Keep("joins", journal)
	fixes.Keep("fixes", journal)
	w.UseInbox(Inbox{Waiting: repos.NewWaitingBooks(w.db), Queue: joins, Fixes: fixes, Joiner: w.joiner})
	return joins, fixes
}

// serving serves a queue until cut is called, which ends the program; over
// returns once that happened and nothing runs any more.
func serving(t *testing.T, queue *jobs.Queue) (cut, over func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	t.Cleanup(func() { cancel(); <-done })
	return cancel, func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("the program does not end")
		}
	}
}

// unbegun asks while the queue is busy, then ends the program before that runs.
func unbegun(t *testing.T, queue *jobs.Queue, ask func() error) {
	t.Helper()
	cut, over := serving(t, queue)
	began := make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
	cut()
	over()
}

// resumed restores a queue and waits until it has done everything.
func resumed(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
	serving(t, queue)
	drained(t, queue)
}

func (w intake) noJobs(t *testing.T) {
	t.Helper()
	var n int
	if err := w.db.QueryRow("SELECT count(*) FROM jobs").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d jobs left, %v", n, err)
	}
}

// A preview, the move to the other lane and the import are done after a restart.
func TestImportOutlivesRestart(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)

	joins, _ := w.keeping(t)
	unbegun(t, joins, func() error { return w.AskPreview(fogFolder, typed(fogBook)) })
	joins, _ = w.keeping(t)
	resumed(t, joins)
	found := w.arrival(t, fogFolder)
	if found.Failed != nil || found.Change == nil {
		t.Fatalf("preview %v %v", found.Change, found.Failed)
	}

	joins, _ = w.keeping(t)
	unbegun(t, joins, func() error { return w.AskStore(fogFolder, found.Change.ID) })
	joins, _ = w.keeping(t)
	resumed(t, joins)
	if _, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
		t.Errorf("still waits: %v", err)
	}
	w.noJobs(t)
}

func TestLaneOutlivesRestart(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	lane := w.arrival(t, fogFolder).OtherLane()
	to, err := w.ShowLane(fogFolder, lane)
	if err != nil {
		t.Fatal(err)
	}

	joins, _ := w.keeping(t)
	unbegun(t, joins, func() error { return w.AskLane(fogFolder, lane) })
	joins, _ = w.keeping(t)
	resumed(t, joins)
	if got := w.arrival(t, to); got.Lane != lane {
		t.Errorf("%+v", got)
	}
	w.noJobs(t)
}

// An import the program died during is finished by the repair at the start;
// the kept job then finds it done and fails nothing.
func TestStoreRepairedAtRestart(t *testing.T) {
	w, fog := failing(t, fogSteps-1, testkit.FailCrashBefore)
	joins, _ := w.keeping(t)
	unbegun(t, joins, func() error { return w.AskStore(fogFolder, fog.Change.ID) })
	dies(t, func() { _ = w.takeIn(fog, fog.Change.ID) })

	w.use(novels, apply.New(w.folders[novels], apply.Writable))
	joins, _ = w.keeping(t)
	if err := w.changes[novels].Repair(); err != nil {
		t.Fatal(err)
	}
	resumed(t, joins)
	if err := joins.Err(askStore, fogFolder); err != nil {
		t.Errorf("the job failed: %v", err)
	}
	if _, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
		t.Errorf("still waits: %v", err)
	}
	w.noJobs(t)
}

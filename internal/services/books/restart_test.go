package books

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"kontor/internal/model"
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
	w.Care = NewCare(w.Service)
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

// A run over books that the end of the program cuts goes on with the others,
// and taking it back does so too.
func TestFixRunOutlivesRestart(t *testing.T) {
	w := newIntake(t)
	for _, title := range []string{"A", "B", "C"} {
		testkit.Audio(t, w.annPath(title+"/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
		write(t, w.annPath(title+"/desc.txt"), "M\xfcller")
	}
	w.rescan(t)
	before := w.tree(t, novels, model.RootLibrary)

	_, fixes := w.keeping(t)
	w.rescan(t)
	cut, over := serving(t, fixes)
	lib := w.changes[novels]
	seen := 0
	lib.Guard(func(model.Change) error {
		if seen++; seen == 1 {
			cut()
		}
		return nil
	})
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	over()

	_, fixes = w.keeping(t)
	// As after a start: the run waits until the library is read, and the scan
	// does not wait for it.
	if err := fixes.Restore(); err != nil {
		t.Fatal(err)
	}
	serving(t, fixes)
	w.AwaitFix(t.Context(), novels)
	w.rescan(t)
	drained(t, fixes)
	now, err := w.Fixing(novels)
	if err != nil || now.Done != 3 || now.Total != 3 || len(now.Skipped) != 0 || now.Run != 1 {
		t.Fatalf("%+v %v", now, err)
	}
	stand, err := repos.NewChanges(w.db).Of(novels).OfRun(1)
	if err != nil || len(stand) != 3 {
		t.Fatalf("%d changes, %v", len(stand), err)
	}

	w.backOutlives(t, stand[0].ID)
	if got := w.tree(t, novels, model.RootLibrary); !maps.Equal(got, before) {
		t.Errorf("%v", got)
	}
	w.noJobs(t)
}

// backOutlives takes run 1 of three books back; the program ends before it
// begins, with one change undone already.
func (w *intake) backOutlives(t *testing.T, undone int64) {
	t.Helper()
	_, fixes := w.keeping(t)
	w.rescan(t)
	unbegun(t, fixes, func() error { return w.AskBack(novels, 1) })
	if _, err := w.changes[novels].Undo(undone); err != nil {
		t.Fatal(err)
	}
	_, fixes = w.keeping(t)
	w.rescan(t)
	resumed(t, fixes)
	now, err := w.Fixing(novels)
	if err != nil || !now.Back || now.Done != 3 || now.Total != 3 {
		t.Errorf("taken back: %+v %v", now, err)
	}
}

// A run over originals that the end of the program cuts goes on, and so does
// bringing them back.
func TestRetireAllOutlivesRestart(t *testing.T) {
	w := many(t)
	before := w.files(t)
	journal := repos.NewJobs(testkit.Database(t))
	start := func() *jobs.Queue {
		queue := jobs.New()
		queue.Keep("fixes", journal)
		w.s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
		w.care = NewCare(w.s)
		return queue
	}

	queue := start()
	cut, over := serving(t, queue)
	w.during(func(n int) error {
		if n == 1 {
			cut()
		}
		return nil
	})
	if err := w.care.AskRetireAll(w.picks(t, "Fog", "Sea")); err != nil {
		t.Fatal(err)
	}
	run := w.care.Retiring().Run
	over()
	if w.there("Fog") || !w.there("Sea") {
		t.Fatal(w.files(t))
	}

	w.during(func(int) error { return nil })
	resumed(t, start())
	if got := w.ended(t); got != "2 of 2" || w.care.Retiring().Run != run || w.there("Sea") {
		t.Fatal(got, w.files(t))
	}

	queue = start()
	unbegun(t, queue, func() error { return w.care.AskRetireBack(run) })
	resumed(t, start())
	if got := w.ended(t); got != "2 of 2" || !maps.Equal(w.files(t), before) {
		t.Error(got, w.files(t))
	}
}

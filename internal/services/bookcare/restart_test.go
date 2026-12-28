package bookcare

import (
	"maps"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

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
		w.s.useInbox(books.Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
		w.care = New(w.s.shelves, w.s.Service)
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

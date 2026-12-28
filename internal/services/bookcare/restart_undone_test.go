package bookcare

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// A run over books does not put right anew what the owner took back before the
// program was back.
func TestFixRunLeavesUndone(t *testing.T) {
	w := newIntake(t)
	for _, title := range []string{"A", "B"} {
		testkit.Audio(t, w.annPath(title+"/a.m4b"), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}})
		write(t, w.annPath(title+"/desc.txt"), "M\xfcller")
	}
	w.rescan(t)

	_, fixes := w.keeping(t)
	w.rescan(t)
	cut, over := serving(t, fixes)
	seen := 0
	w.changes[novels].Guard(func(model.Change) error {
		if seen++; seen == 1 {
			cut()
		}
		return nil
	})
	if err := w.AskTexts(novels, w.picks(t)); err != nil {
		t.Fatal(err)
	}
	over()

	log := repos.NewChanges(w.db).Of(novels)
	stand, err := log.OfRun(1)
	if err != nil || len(stand) != 1 {
		t.Fatal(stand, err)
	}
	_, fixes = w.keeping(t)
	if _, err := w.changes[novels].Undo(stand[0].ID); err != nil {
		t.Fatal(err)
	}
	w.rescan(t)
	resumed(t, fixes)
	after, err := log.OfRun(1)
	if err != nil || len(after) != 1 || after[0].Folder == stand[0].Folder {
		t.Errorf("standing: %+v %v", after, err)
	}
}

// A run over originals does not retire anew what the owner brought back before
// the program was back.
func TestRetireRunLeavesUndone(t *testing.T) {
	w := many(t)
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

	w.during(func(int) error { return nil })
	stand, err := w.care.RetiredIn(run)
	if err != nil || len(stand) != 1 {
		t.Fatal(stand, err)
	}
	if _, err := w.changes[stand[0].Library].Undo(stand[0].ID); err != nil {
		t.Fatal(err)
	}
	resumed(t, start())
	if !w.there("Fog") || w.there("Sea") {
		t.Error(w.files(t))
	}
}

package books

import (
	"database/sql"
	"errors"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// broke counts the kept jobs as begun three times without an end.
func broke(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec("UPDATE jobs SET tries = 3"); err != nil {
		t.Fatal(err)
	}
}

// An import given up after restarts is told on its book.
func TestStoreGivenUpShows(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	joins, _ := w.keeping(t)
	unbegun(t, joins, func() error { return w.AskPreview(fogFolder, typed(fogBook)) })
	joins, _ = w.keeping(t)
	resumed(t, joins)
	id := w.arrival(t, fogFolder).Change.ID

	joins, _ = w.keeping(t)
	unbegun(t, joins, func() error { return w.AskStore(fogFolder, id) })
	joins, _ = w.keeping(t)
	broke(t, w.db)
	resumed(t, joins)
	if got := w.arrival(t, fogFolder); !errors.Is(got.Failed, jobs.ErrGivenUp) {
		t.Errorf("%v", got.Failed)
	}
}

// A run over books given up after restarts is told for its library.
func TestFixGivenUpShows(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.annPath("A/a.m4b"), map[string][]string{"ALBUM": {"A"}, "ARTIST": {"Ann"}})
	write(t, w.annPath("A/desc.txt"), "M\xfcller")
	w.rescan(t)

	_, fixes := w.keeping(t)
	w.rescan(t)
	unbegun(t, fixes, func() error { return w.AskTexts(novels, w.picks(t)) })
	_, fixes = w.keeping(t)
	broke(t, w.db)
	resumed(t, fixes)
	if got, err := w.Fixing(novels); err != nil || !got.GaveUp {
		t.Errorf("%+v %v", got, err)
	}
}

// Moves of originals given up after restarts are told: the run over many and
// the one by its button.
func TestRetireGivenUpShows(t *testing.T) {
	w := many(t)
	db := testkit.Database(t)
	journal := repos.NewJobs(db)
	start := func() *jobs.Queue {
		queue := jobs.New()
		queue.Keep("fixes", journal)
		w.s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
		w.care = NewCare(w.s)
		return queue
	}
	shown := w.picks(t, "Sea")[0].Book

	queue := start()
	unbegun(t, queue, func() error { return w.care.AskRetireAll(w.picks(t, "Fog")) })
	broke(t, db)
	queue = start()
	resumed(t, queue)
	if got := w.care.Retiring(); !got.GaveUp {
		t.Errorf("run: %+v", got)
	}

	queue = start()
	unbegun(t, queue, func() error { return w.s.AskRetire("Sea", shown) })
	broke(t, db)
	queue = start()
	resumed(t, queue)
	if got, err := w.s.Review(); err != nil || !got.GaveUp {
		t.Errorf("button: %v %v", got.GaveUp, err)
	}
}

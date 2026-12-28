package books

import (
	"database/sql"
	"errors"
	"testing"

	"kontor/internal/services/jobs"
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

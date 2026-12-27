package web_test

import (
	"database/sql"
	"strings"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

const gaveUpText = "Aufgegeben: Kontor ist dreimal dabei abgebrochen."

// givenUp puts a job into a queue that was begun three times and never ended.
func givenUp(t *testing.T, d *sql.DB, queue *jobs.Queue, kind, key string) {
	t.Helper()
	journal := repos.NewJobs(d)
	queue.Keep("broken", journal)
	seq, err := journal.Add("broken", kind, key, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := journal.Try("broken", seq); err != nil {
			t.Fatal(err)
		}
	}
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
}

func TestBookGivenUpShows(t *testing.T) {
	a := newArrivals(t)
	givenUp(t, a.db, a.queue, "store", fogArrival)
	if body := page(t, a.server, "/eingang/hoerbuch?folder="+strings.NewReplacer("#", "%23", " ", "+", "?", "%3F").Replace(fogArrival)); !strings.Contains(body, gaveUpText) {
		t.Error(body)
	}
}

func TestCareGivenUpShows(t *testing.T) {
	s := originalsPages(t, nil, readOnly, nil)
	givenUp(t, s.db, s.fixes, "fix", shelfName)
	if body := page(t, s.server, "/hoerbuecher/"+shelfName+"/wartung"); !strings.Contains(body, gaveUpText) {
		t.Error(body)
	}
}

func TestOriginalsGivenUpShows(t *testing.T) {
	for _, kind := range []string{"originals.retire-all", "originals.retire"} {
		s := originalsPages(t, nil, readOnly, nil)
		s.stored(t, "Fog", 0, 0, "open")
		key := ""
		if kind == "originals.retire" {
			key = "Fog"
		}
		givenUp(t, s.db, s.fixes, kind, key)
		if body := page(t, s.server, originalsPage); !strings.Contains(body, gaveUpText) {
			t.Error(kind, body)
		}
	}
}

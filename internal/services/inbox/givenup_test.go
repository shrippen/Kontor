package inbox

import (
	"testing"

	"kontor/internal/repos"
)

// What was given up is told on the row of its folder.
func TestGivenUpShows(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	rows, err := w.rewired().Results()
	must(t, err)
	if len(rows) != 1 || rows[0].GivenUp {
		t.Fatalf("%+v", rows)
	}

	kept := repos.NewJobs(w.db)
	seq, err := kept.Add(keptQueue, string(askPreview), "preview/Fog", []byte("{}"))
	must(t, err)
	for range 3 {
		must(t, kept.Try(keptQueue, seq))
	}
	s := w.rewired()
	must(t, s.queue.Restore())
	rows, err = s.Results()
	must(t, err)
	if len(rows) != 1 || !rows[0].GivenUp {
		t.Errorf("%+v", rows)
	}
}

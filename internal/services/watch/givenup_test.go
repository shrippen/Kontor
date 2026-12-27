package watch

import (
	"errors"
	"testing"

	"kontor/internal/services/jobs"
)

// A request that broke down the program each time is told on the artist's page.
func TestGivenUpShows(t *testing.T) {
	w := newWorld(t)
	queue, journal := w.keeping(t)
	seq, err := journal.Add("follows", string(runReleases), ann, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := journal.Try("follows", seq); err != nil {
			t.Fatal(err)
		}
	}
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
	got, err := w.Discography(ann)
	if err != nil || !errors.Is(got.Failed, jobs.ErrGivenUp) {
		t.Errorf("%v %v", got.Failed, err)
	}
}

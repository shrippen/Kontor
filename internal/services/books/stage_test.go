package books

import (
	"context"
	"testing"

	"kontor/internal/services/jobs"
)

// A book that is being joined or stored is Kontor's turn, one whose preview waits
// for a click is ready.
func TestWaitingStages(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	counts := func(when string, ready, working int) {
		t.Helper()
		got, err := w.Waiting()
		must(t, err)
		if got.All != 1 || got.Ready != ready || got.Working != working {
			t.Errorf("%s: %+v", when, got)
		}
	}
	counts("new", 0, 0)

	release := make(chan struct{})
	must(t, w.in.Queue.Add(held(release)))
	must(t, w.AskPreview(fogFolder, typed(fogBook)))
	counts("being joined", 0, 1)
	close(release)
	w.idle(t)
	counts("preview made", 1, 0)

	release = make(chan struct{})
	must(t, w.in.Queue.Add(held(release)))
	must(t, w.AskStore(fogFolder, w.arrival(t, fogFolder).Change.ID))
	counts("being stored", 0, 1)
	close(release)
	w.idle(t)
}

// held is a job that waits for release.
func held(release chan struct{}) jobs.Job {
	return jobs.Job{Kind: "test", Run: func(context.Context) error { <-release; return nil }}
}

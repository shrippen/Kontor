package inbox

import (
	"context"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// A reading that ends while the page of a pairing is read is not lost: the
// page shows the pairing, or says that it is still read.
func TestPairEndsWhileRead(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac")

	// The reading waits behind a job held open.
	free := make(chan struct{})
	must(t, w.queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-free; return nil }}))
	must(t, w.AskPairing(folder, ferry))

	// It ends right after the page has read what is stored.
	read := testkit.Between(t, w.db, "FROM pairings", func() {
		close(free)
		w.idle(t, folder)
	})
	reader := New(w.prep, w.folders, w.changes, repos.NewMatches(read), w.albums, w.rules, w.queue)

	view, err := reader.Pairing(folder)
	must(t, err)
	if view.State == PairNone {
		t.Errorf("neither read nor reading: %+v", view)
	}
}

package fetch_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/fetch"
)

// A handover that ends wakes the queue: "try again" may have come while it
// still ran, and was passed over then.
func TestHandWakesQueue(t *testing.T) {
	r := newRig(t, "one")
	r.music("one", 1)
	r.start("", fetch.Fetching)
	r.queue()
	held := r.ended(model.DownloadHeld)
	r.stop()
	r.stop = func() {}

	r.s.Unserved()
	check(t, r.s.Hand(held.ID))
	if !r.s.Woken() {
		t.Error("the queue sleeps on")
	}
}

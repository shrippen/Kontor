package inbox

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

// failingWait has so many folders of prepare whose search fails for good,
// named before all others.
func failingWait(t *testing.T, n int) *waitWorld {
	t.Helper()
	w := newWait(t)
	w.bad = "broken"
	for i := range n {
		w.album(t, fmt.Sprintf("prepare/A%02d", i), fmt.Sprintf("broken %02d", i))
	}
	return w
}

// album puts a folder of one track of the named album into the inbox.
func (w *waitWorld) album(t *testing.T, folder, name string) {
	t.Helper()
	w.files(t, folder, 1, func(int) model.Tags {
		return model.Tags{model.TagAlbum: {name}, model.TagArtist: {"Ann"}}
	})
}

// Ten folders whose search always fails do not keep a new one from being
// searched (#176).
func TestFailingHoldsNoNewOne(t *testing.T) {
	t.Parallel() // each search waits a second for MusicBrainz' sake
	w := failingWait(t, waitBatch)
	w.album(t, "prepare/New", "Fog")
	now := time.Now().Add(time.Minute)

	w.pass(t, now)
	w.pass(t, now.Add(time.Second))
	if w.row(t, "prepare/New").Folder == "" {
		t.Error("the new folder was not searched in the second pass")
	}
}

// Many failing folders: all others are searched, each failing one is still
// tried now and then, and no pass asks more than before.
func TestFailingTakeTurns(t *testing.T) {
	t.Parallel()
	const failing, healthy = 30, 5
	w := failingWait(t, failing)
	for i := range healthy {
		w.album(t, fmt.Sprintf("prepare/Z%d", i), fmt.Sprintf("Fog %d", i))
	}

	now := time.Now().Add(time.Minute)
	// An hour a pass, until each had its turn.
	turns := func() bool {
		for i := range healthy {
			if w.row(t, fmt.Sprintf("prepare/Z%d", i)).Folder == "" {
				return false
			}
		}
		return len(w.asked) == failing && slices.Min(slices.Collect(maps.Values(w.asked))) > 1
	}
	for pass := 0; pass < 100 && !turns(); pass++ {
		if n := w.pass(t, now); n > waitBatch {
			t.Fatalf("%d searches in a pass, at most %d", n, waitBatch)
		}
		now = now.Add(time.Hour)
	}

	for i := range healthy {
		if folder := fmt.Sprintf("prepare/Z%d", i); w.row(t, folder).Folder == "" {
			t.Errorf("%s was never searched", folder)
		}
	}
	if len(w.asked) != failing {
		t.Errorf("%d failing folders were tried, want %d", len(w.asked), failing)
	}
	for query, n := range w.asked {
		if n < 2 {
			t.Errorf("%s was tried %d times", query, n)
		}
	}
}

// With MusicBrainz gone not every folder is tried: after a pass in which all
// failed, one asks for it, until it answers again.
func TestGoneAsksOnce(t *testing.T) {
	t.Parallel()
	w := failingWait(t, 3*waitBatch)
	w.bad, w.down = "", true
	now := time.Now().Add(time.Minute)

	for i, want := range []int{waitBatch, 1, 1} {
		if n := w.pass(t, now); n != want {
			t.Errorf("pass %d: %d searches, want %d", i+1, n, want)
		}
		now = now.Add(time.Second)
	}

	w.down = false
	w.pass(t, now)
	if n := w.pass(t, now.Add(time.Second)); n != waitBatch {
		t.Errorf("%d searches once it is back, want %d", n, waitBatch)
	}
}

// The page is told of a failing search and when it goes on: in the row, and
// for a folder that has none yet.
func TestFailingIsSaid(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	w.album(t, "prepare/Old", "Fog")
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	w.down = true
	w.album(t, "prepare/New", "Sea")
	now = now.Add(25 * time.Hour)
	w.pass(t, now)

	rows, err := w.Results()
	must(t, err)
	if len(rows) != 1 || !rows[0].Failed || !rows[0].Next.Equal(now) {
		t.Fatalf("rows %+v", rows)
	}
	unlisted := w.Unlisted(rows)
	if len(unlisted) != 1 || unlisted[0].Folder != "prepare/New" {
		t.Fatalf("unlisted %+v", unlisted)
	}

	w.down = false
	w.pass(t, now.Add(time.Second))
	rows, err = w.Results()
	must(t, err)
	if len(rows) != 2 || rows[0].Failed || rows[1].Failed || len(w.Unlisted(rows)) != 0 {
		t.Errorf("still failing: %+v", rows)
	}
}

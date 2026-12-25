package inbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// The searches below each take a second, MusicBrainz' rate: hence few
// passes, and the tests run side by side.

// album puts a folder of one track of the named album into the inbox; one
// named "broken …" is a search that always fails, "" one that asks nothing.
func (w *waitWorld) album(t *testing.T, folder, name string) {
	t.Helper()
	w.bad = "broken"
	w.files(t, folder, 1, func(int) model.Tags {
		return model.Tags{model.TagAlbum: {name}, model.TagArtist: {"Ann"}}
	})
}

// broken puts so many folders whose search fails into prepare, first by name.
func (w *waitWorld) broken(t *testing.T, n int) {
	t.Helper()
	for i := range n {
		w.album(t, fmt.Sprintf("prepare/A%02d", i), fmt.Sprintf("broken %02d", i))
	}
}

// requests checks how often MusicBrainz is asked in each of the passes.
func (w *waitWorld) requests(t *testing.T, now time.Time, want ...int) time.Time {
	t.Helper()
	for i, n := range want {
		now = now.Add(time.Second)
		if got := w.pass(t, now); got != n {
			t.Fatalf("pass %d: %d searches, want %d", i+1, got, n)
		}
	}
	return now
}

// Ten folders whose search always fails do not keep a new one from being
// searched (#176), nor one written to since.
func TestFailingHoldsNoNewOne(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	w.broken(t, waitBatch)
	now := w.requests(t, time.Now().Add(time.Minute), 3, 3, 3, 3)

	w.album(t, "prepare/New", "Fog")
	now = now.Add(time.Second)
	w.pass(t, now)
	if w.row(t, "prepare/New").Folder == "" {
		t.Fatal("the new folder was not searched in the next pass")
	}

	w.album(t, "prepare/A09", "Sea again")
	w.pass(t, now.Add(time.Second))
	if w.row(t, "prepare/A09").Folder == "" {
		t.Error("the folder written to was not searched first")
	}
}

// Failing folders take turns: those behind them are reached, and each is
// tried again.
func TestFailingTakeTurns(t *testing.T) {
	t.Parallel()
	const failing, healthy = 9, 2
	w := newWait(t)
	w.broken(t, failing)
	for i := range healthy {
		w.album(t, fmt.Sprintf("prepare/Z%d", i), fmt.Sprintf("Fog %d", i))
	}

	// Three passes go through the failing ones, the fourth reaches the rest
	// and begins again.
	w.requests(t, time.Now().Add(time.Minute), 3, 3, 3, healthy+maxMisses)
	for i := range healthy {
		if folder := fmt.Sprintf("prepare/Z%d", i); w.row(t, folder).Folder == "" {
			t.Errorf("%s was never searched", folder)
		}
	}
	for i := range failing {
		query := fmt.Sprintf(`release:"broken %02d" AND artist:"Ann" tracks:1`, i)
		want := 1
		if i < maxMisses {
			want = 2
		}
		if w.asked[query] != want {
			t.Errorf("A%02d asked %d times, want %d", i, w.asked[query], want)
		}
	}
}

// An answer starts the count of failures anew; a folder MusicBrainz is not
// asked about counts for nothing.
func TestFailingInARow(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	for i, name := range []string{"broken 0", "broken 1", "Fog", "broken 3", "broken 4", "", "broken 6", "Sea"} {
		w.album(t, fmt.Sprintf("prepare/%d", i), name)
	}

	w.requests(t, time.Now().Add(time.Minute), 6)
	if w.row(t, "prepare/5").Problem == "" {
		t.Error("the folder without names is not listed")
	}
	if w.row(t, "prepare/7").Folder != "" {
		t.Error("searched after three failures in a row")
	}
}

// With MusicBrainz gone a pass costs three searches; once it is back the
// next one searches all.
func TestGoneAndBack(t *testing.T) {
	t.Parallel()
	const folders = 7
	w := newWait(t)
	for i := range folders {
		w.album(t, fmt.Sprintf("prepare/%d", i), fmt.Sprintf("Fog %d", i))
	}
	w.down = true
	now := w.requests(t, time.Now().Add(time.Minute), 3, 3)

	w.down = false
	w.requests(t, now, folders)
}

// Whether a folder is due is asked right before its search: a preview made
// during the pass holds it back.
func TestDueRightBefore(t *testing.T) {
	t.Parallel()
	w := newWait(t, "prepare/A", "prepare/B")
	served(t, w.Service)
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	now = now.Add(25 * time.Hour)
	w.onSearch = func() {
		w.onSearch = nil
		w.planned(t, "prepare/B", now)
	}
	w.requests(t, now, 1)
}

// The page is told of a failing search: in the row, unless nothing tries it
// again, and by name for a folder that has no row.
func TestFailingIsSaid(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	served(t, w.Service)
	w.album(t, "prepare/Old", "Fog")
	now := time.Now().Add(time.Minute)
	w.pass(t, now)

	w.down = true
	w.album(t, "prepare/New", "Sea")
	now = now.Add(25 * time.Hour)
	w.pass(t, now)
	said := func(failed bool, unlisted ...string) {
		t.Helper()
		rows, err := w.Results()
		must(t, err)
		if len(rows) != 1 || rows[0].Failed != failed || !slices.Equal(w.Unlisted(rows), unlisted) {
			t.Fatalf("rows %+v, unlisted %q", rows, w.Unlisted(rows))
		}
	}
	said(true, "prepare/New")

	w.planned(t, "prepare/Old", now)
	said(false, "prepare/New")

	must(t, (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary))
	w.rules.Quiet = 0
	must(t, w.shelveLocked(context.Background(), model.Found{Folder: "prepare/New"}, ask{kind: askTrash}))
	said(false)
}

// A folder that is gone is forgotten.
func TestFailingGone(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	w.broken(t, 1)
	now := w.requests(t, time.Now().Add(time.Minute), 1)

	must(t, os.RemoveAll(filepath.Join(w.folders[model.RootInbox], "prepare/A00")))
	w.requests(t, now, 0)
	if got := w.Unlisted(nil); len(got) != 0 {
		t.Errorf("unlisted %q", got)
	}
}

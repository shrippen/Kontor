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

// row is the page's row of the folder; unlisted the failing folders without one.
func (w *waitWorld) shown(t *testing.T, folder string) (row Result, unlisted []string) {
	t.Helper()
	rows, err := w.Results()
	must(t, err)
	unlisted, err = w.Unlisted(rows)
	must(t, err)
	for _, r := range rows {
		if r.Folder == folder {
			row = r
		}
	}
	return row, unlisted
}

// A new folder whose search fails is named until a search finds it an answer.
func TestFailingNew(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	w.down = true
	w.album(t, "prepare/New", "Sea")
	now := w.requests(t, time.Now().Add(time.Minute), 1)
	if _, unlisted := w.shown(t, ""); !slices.Equal(unlisted, []string{"prepare/New"}) {
		t.Fatalf("unlisted %q", unlisted)
	}

	w.down = false
	w.requests(t, now, 1)
	if row, unlisted := w.shown(t, "prepare/New"); row.Folder == "" || row.Failed || len(unlisted) != 0 {
		t.Errorf("still failing: %+v, unlisted %q", row, unlisted)
	}
}

// A search by hand that fails leaves the date of the next one, as long as it
// lies ahead; one that is answered ends the failure.
func TestFailingByHand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWait(t)
	served(t, w.Service)
	w.album(t, "prepare/Old", "Fog")
	w.pass(t, time.Now().Add(time.Minute))

	w.down = true
	must(t, w.searchLocked(ctx, w.row(t, "prepare/Old")))
	stored := w.row(t, "prepare/Old")
	if row, _ := w.shown(t, "prepare/Old"); !row.Failed || !row.Next.Equal(stored.Searched.Add(w.rules.Again[0])) {
		t.Errorf("failed %v, next %v", row.Failed, row.Next)
	}

	stored.Searched = stored.Searched.Add(-48 * time.Hour)
	must(t, w.matches.Set(stored))
	if row, _ := w.shown(t, "prepare/Old"); !row.Failed || !row.Next.IsZero() {
		t.Errorf("overdue: failed %v, next %v", row.Failed, row.Next)
	}

	w.planned(t, "prepare/Old", time.Now().Add(time.Hour))
	if row, _ := w.shown(t, "prepare/Old"); row.Failed {
		t.Error("a preview holds the search back, yet it is said to go on")
	}

	w.down = false
	must(t, w.searchLocked(ctx, stored))
	if _, ok := w.lastMiss("prepare/Old"); ok {
		t.Error("answered, yet still failing")
	}
}

// The row says nothing of a search that failed before the folder was moved
// away and back, and does once a search fails where it is now.
func TestFailingMovedBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, _ := heardSure(t)

	w.down = true
	must(t, w.searchLocked(ctx, w.row(t, "prepare/Fer")))
	if _, ok := w.lastMiss("prepare/Fer"); !ok {
		t.Fatal("the search did not fail")
	}
	for _, move := range []ask{{kind: askMove, folder: "prepare/Fer", lane: previewLane}, {kind: askMove, folder: "preview/Fer", lane: waitLane}} {
		must(t, w.takeAsked(ctx, move))
	}
	row, _ := w.shown(t, "prepare/Fer")
	if row.Folder == "" || row.Failed {
		t.Errorf("moved back and not searched since: %+v", row)
	}

	must(t, w.searchLocked(ctx, w.row(t, "prepare/Fer")))
	if row, _ := w.shown(t, "prepare/Fer"); !row.Failed {
		t.Error("its failing search is not said where it lies now")
	}
}

// A folder that was answered before, came back under its name and fails: the
// row says so.
func TestFailingCameBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWait(t)
	served(t, w.Service)
	w.album(t, "prepare/Old", "Fog")
	w.pass(t, time.Now().Add(time.Minute))
	w.moved(t, "prepare/Old")

	w.down = true
	must(t, w.searchLocked(ctx, w.row(t, "prepare/Old")))
	if row, _ := w.shown(t, "prepare/Old"); !row.Failed {
		t.Error("its failing search is not said")
	}
}

// A folder written to is searched again, whatever held it before.
func TestFailingWritten(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	served(t, w.Service)
	w.album(t, "prepare/Old", "Fog")
	now := time.Now().Add(time.Minute)
	w.pass(t, now)
	w.planned(t, "prepare/Old", now.Add(time.Hour))

	w.down = true
	w.album(t, "prepare/Old", "Fog again")
	w.requests(t, now, 1)
	if row, _ := w.shown(t, "prepare/Old"); !row.Failed {
		t.Error("its failing search is not said")
	}
}

// moved writes into the log that the files of a folder left it, as an import,
// a split, a move or the trash does.
func (w *waitWorld) moved(t *testing.T, folder string) {
	t.Helper()
	from := model.Place{Root: model.RootInbox, Rel: folder + "/01.flac"}
	_, err := w.log.Add(model.Change{Kind: model.ChangeShelve, Origin: model.OriginOwner, State: model.StateApplied, Folder: folder, Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "x/01.flac"}},
	}})
	if err != nil {
		t.Error(err)
	}
}

// A folder whose files a change took is not named, also before the next pass,
// and also when that happens while it is searched.
func TestFailingMovedOn(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	w.down = true
	w.album(t, "prepare/New", "Sea")
	now := w.requests(t, time.Now().Add(time.Minute), 1)
	w.moved(t, "prepare/New")
	if _, unlisted := w.shown(t, ""); len(unlisted) != 0 {
		t.Errorf("unlisted %q after the move", unlisted)
	}

	// It came back under that name and fails again: named again, until a
	// change takes its files during the search.
	now = w.requests(t, now, 1)
	if _, unlisted := w.shown(t, ""); !slices.Equal(unlisted, []string{"prepare/New"}) {
		t.Fatalf("unlisted %q after it came back", unlisted)
	}
	w.onSearch = func() { w.moved(t, "prepare/New") }
	w.requests(t, now, 1)
	if _, unlisted := w.shown(t, ""); len(unlisted) != 0 {
		t.Errorf("unlisted %q after a move during the search", unlisted)
	}
}

// A folder that is gone is forgotten.
func TestFailingGone(t *testing.T) {
	t.Parallel()
	w := newWait(t)
	w.broken(t, 1)
	now := w.requests(t, time.Now().Add(time.Minute), 1)

	must(t, os.RemoveAll(filepath.Join(w.folders[model.RootInbox], "prepare/A00")))
	w.requests(t, now, 0)
	got, err := w.Unlisted(nil)
	must(t, err)
	if len(got) != 0 {
		t.Errorf("unlisted %q", got)
	}
}

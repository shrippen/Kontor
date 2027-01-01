package library_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// checked runs the check and wants so many files read and found damaged.
func (w world) checked(t *testing.T, files, damaged int) {
	t.Helper()
	before := testkit.Tree(t, w.folders[model.RootLibrary])
	n, bad, err := w.library.CheckSound(context.Background())
	if err != nil || n != files || bad != damaged {
		t.Errorf("%d files checked, %d damaged, %v, want %d, %d", n, bad, err, files, damaged)
	}
	if after := testkit.Tree(t, w.folders[model.RootLibrary]); !maps.Equal(before, after) {
		t.Error("the check changed the library")
	}
}

// damagedHints are the damaged files the maintenance page names, by album.
func (w world) damagedHints(t *testing.T) map[string][]model.Damaged {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]model.Damaged{}
	for _, h := range hints {
		if h.Kind == model.HintDamaged {
			out[h.Card.Folder] = h.Damaged
		}
	}
	return out
}

// cut takes the second half off a file.
func (w world) cut(t *testing.T, rel string) { w.shorten(t, rel, 2) }

// shorten takes the last part of so many off a file.
func (w world) shorten(t *testing.T, rel string, parts int64) {
	t.Helper()
	info, err := os.Stat(w.path(rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(w.path(rel), info.Size()-info.Size()/parts); err != nil {
		t.Fatal(err)
	}
	// Another time for sure, whatever the disk's clock ticks in.
	later := info.ModTime().Add(time.Minute)
	if err := os.Chtimes(w.path(rel), later, later); err != nil {
		t.Fatal(err)
	}
}

// Each file is read once; a damaged one shows on the maintenance page (Z-02).
func TestCheckSound(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"A/1.flac", "A/2.flac", "B/1.flac"} {
		w.audio(t, name, model.Tags{"TITLE": {name}})
	}
	w.cut(t, "A/2.flac")
	w.scan(t, library.Result{Albums: 2, Read: 2})
	if done, all, err := w.library.Checked(); done != 0 || all != 3 || err != nil {
		t.Errorf("before: %d of %d, %v", done, all, err)
	}

	w.checked(t, 3, 1)
	w.checked(t, 0, 0)
	if got := w.damagedHints(t); len(got) != 1 || len(got["A"]) != 1 || got["A"][0].File != "2.flac" || got["A"][0].What == model.Whole {
		t.Errorf("hints %v", got)
	}
	if done, all, err := w.library.Checked(); done != 3 || all != 3 || err != nil {
		t.Errorf("after: %d of %d, %v", done, all, err)
	}
}

// A file written to since the last scan waits for the next one; then only
// such files are read, and a replaced one no longer shows.
func TestCheckSoundChanged(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"A/1.flac", "A/2.flac", "B/1.flac"} {
		w.audio(t, name, model.Tags{"TITLE": {name}})
	}
	whole, err := os.ReadFile(w.path("A/2.flac"))
	if err != nil {
		t.Fatal(err)
	}
	w.cut(t, "A/2.flac")
	w.scan(t, library.Result{Albums: 2, Read: 2})
	w.checked(t, 3, 1)

	if err := os.WriteFile(w.path("A/2.flac"), whole, 0o644); err != nil {
		t.Fatal(err)
	}
	w.cut(t, "B/1.flac")
	w.checked(t, 0, 0)
	w.scan(t, library.Result{Albums: 2, Read: 2})
	if got := w.damagedHints(t); len(got) != 0 {
		t.Errorf("the replaced file still shows: %v", got)
	}
	w.checked(t, 2, 1)
	if got := w.damagedHints(t); len(got) != 1 || len(got["B"]) != 1 {
		t.Errorf("hints %v", got)
	}
}

// Another disk in the library's place is not checked, and the end of the
// quiet hours stops the check.
func TestCheckSoundStops(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/1.flac", model.Tags{"TITLE": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	over, stop := context.WithCancel(context.Background())
	stop()
	if n, _, err := w.library.CheckSound(over); n != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("%d checked, %v", n, err)
	}
	if err := repos.NewMark(w.db).Set("another"); err != nil {
		t.Fatal(err)
	}
	if n, _, err := w.library.CheckSound(context.Background()); n != 0 || !errors.Is(err, library.ErrNotLibrary) {
		t.Errorf("%d checked, %v", n, err)
	}
}

// A file that cannot be read is named too, and tried again each time.
func TestCheckSoundUnread(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}
	w := newWorld(t)
	w.audio(t, "A/1.flac", model.Tags{"TITLE": {"One"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if err := os.Chmod(w.path("A/1.flac"), 0); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if n, bad, err := w.library.CheckSound(context.Background()); n != 1 || bad != 1 || err != nil {
			t.Errorf("%d checked, %d damaged, %v, want 1, 1", n, bad, err)
		}
	}
	if got := w.damagedHints(t)["A"]; len(got) != 1 || got[0].What != "unread" {
		t.Errorf("hints %v", got)
	}
	if err := os.Chmod(w.path("A/1.flac"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.checked(t, 1, 0)
	if got := w.damagedHints(t); len(got) != 0 {
		t.Errorf("readable again, but %v", got)
	}
}

// A folder renamed after the check counts as not checked where it lies now.
func TestCheckedCount(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/1.flac", model.Tags{"TITLE": {"One"}})
	w.audio(t, "B/1.flac", model.Tags{"TITLE": {"Two"}})
	w.scan(t, library.Result{Albums: 2, Read: 2})
	w.checked(t, 2, 0)
	if err := os.Rename(w.path("B"), w.path("C")); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 2, Read: 1, Gone: 1})
	if done, all, err := w.library.Checked(); done != 1 || all != 2 || err != nil {
		t.Errorf("%d of %d, %v, want 1 of 2", done, all, err)
	}
}

// lastBytes cuts a few bytes only, for shorten: less than the last frame.
const lastBytes = 400

// A file that lacks only its last moment is not damage to the library.
func TestCheckSoundFrayed(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "A/1.flac", model.Tags{"TITLE": {"One"}})
	w.shorten(t, "A/1.flac", lastBytes)
	w.scan(t, library.Result{Albums: 1, Read: 1})

	w.checked(t, 1, 0)
	w.checked(t, 0, 0)
	if got := w.damagedHints(t); len(got) != 0 {
		t.Errorf("hints %v", got)
	}
	frayed, err := repos.NewAlbums(w.db).Frayed()
	if want := []model.Damaged{{File: "1.flac", What: model.Frayed}}; err != nil || !slices.Equal(frayed["A"], want) {
		t.Errorf("frayed %v %v", frayed, err)
	}
}

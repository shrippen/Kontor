package setup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/settings"
)

// Saved again before the restart, the way back is still the version that ran,
// not the first of the two nobody tried.
func TestSaveTwiceBeforeRestart(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.stage("sure", "95"))
	b.must(b.save())
	b.must(b.stage("report", "daily"))
	b.must(b.save())
	if _, err := settings.Starting(b.Dir); err != nil {
		t.Fatal(err)
	}
	b.must(settings.TakeBack(b.Dir, errors.New("no")))
	b.holds(plain)
}

// Without a note of the way back kontor.yaml stays as it is.
func TestSaveWithoutWayBack(t *testing.T) {
	b := newBench(t, plain)
	// A folder with something in it cannot be replaced by the note.
	if err := os.MkdirAll(filepath.Join(b.Dir, "kontor-trial.yaml", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	b.must(b.stage("sure", "95"))
	if err := b.save(); err == nil {
		t.Error("saved without a way back")
	}
	b.holds(plain)
	if b.again != 0 || b.Count() != 1 {
		t.Error("restarts", b.again, "left", b.Count())
	}
	left, err := filepath.Glob(filepath.Join(b.Dir, "*.part"))
	if err != nil || len(left) > 0 {
		t.Error("left", strings.Join(left, " "), err)
	}
}

// A list filled and emptied again is no change.
func TestStageEmptyList(t *testing.T) {
	b := newBench(t, plain)
	b.must(b.stage("trusted_proxies", "172.18.0.2"))
	b.must(b.stage("trusted_proxies", ""))
	if b.Count() != 0 {
		t.Error("counts", b.Count(), "shows", b.planned().Changes)
	}
}

// A key that cannot be read any more can be removed.
func TestRemoveLostKey(t *testing.T) {
	b := newBench(t, plain)
	b.store["KEY_A"] = []byte("sealed with another secret")
	b.Keys = NewRing(names, func(string) string { return "" }, secret, b.store)
	b.must(b.StageKey("KEY_A", ""))
	b.must(b.save())
	if _, there := b.store["KEY_A"]; there {
		t.Error("it is still there")
	}
}

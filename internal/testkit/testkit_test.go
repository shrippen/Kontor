package testkit_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/testkit"
)

// A file Kontor probes a folder with may be gone between being listed and
// read: Tree leaves it out. A link to nothing reads the same way.
func TestTreeProbeGone(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("nowhere", filepath.Join(dir, ".kontor-probe")); err != nil {
		t.Fatal(err)
	}
	if got := testkit.Tree(t, dir); len(got) != 1 {
		t.Errorf("tree %v, want the folder alone", got)
	}
}

// A probe that is there when it is read and removed a moment later belongs
// to no tree.
func TestTreeProbePassing(t *testing.T) {
	dir := t.TempDir()
	probe := filepath.Join(dir, ".kontor-probe")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	removed := make(chan error, 1)
	time.AfterFunc(50*time.Millisecond, func() { removed <- os.Remove(probe) })
	if got := testkit.Tree(t, dir); len(got) != 1 {
		t.Errorf("tree %v, want the folder alone", got)
	}
	if err := <-removed; err != nil {
		t.Error(err)
	}
}

// One that stays was left behind and does, and no probe is waited for again.
func TestTreeProbeLeft(t *testing.T) {
	t.Cleanup(testkit.ForgetLeft) // the other tests wait again
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".kontor-probe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := testkit.Tree(t, dir); len(got) != 2 {
		t.Errorf("tree %v, want the probe left behind", got)
	}

	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, ".kontor-probe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const atOnce = 500 * time.Millisecond // far below the wait for a probe
	start := time.Now()
	if got := testkit.Tree(t, other); len(got) != 2 {
		t.Errorf("tree %v, want the probe left behind", got)
	}
	if took := time.Since(start); took > atOnce {
		t.Errorf("took %s the second time", took)
	}
}

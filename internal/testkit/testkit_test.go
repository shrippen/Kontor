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
// to no tree; one that stays was left behind and does.
func TestTreeProbePassing(t *testing.T) {
	dir := t.TempDir()
	probe := filepath.Join(dir, ".kontor-probe")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := testkit.Tree(t, dir); len(got) != 2 {
		t.Errorf("tree %v, want the probe left behind", got)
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

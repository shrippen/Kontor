package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// wait is how long a test waits for a signal that must come, also on a busy
// machine.
const wait = 30 * time.Second

func TestChanges(t *testing.T) {
	root := t.TempDir()
	changes, err := Changes(t.Context(), []string{root, filepath.Join(root, "missing")})
	if err != nil {
		t.Fatal(err)
	}

	// A folder copied in whole: its files are written right after it is
	// made, maybe before its watch is in place.
	album := filepath.Join(root, "Ann - Fog", "CD1")
	if err := os.MkdirAll(album, 0o755); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "new folder")
	drain(changes)

	// A file written later in the new folder must be seen too.
	time.Sleep(100 * time.Millisecond)
	drain(changes)
	if err := os.WriteFile(filepath.Join(album, "01.flac"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "file in a new folder")
}

// A root that is made later is watched too, as a lane of the inbox a first upload
// makes. What else comes beside it is not told.
func TestChangesRootMadeLater(t *testing.T) {
	above := t.TempDir()
	root := filepath.Join(above, "preview")
	changes, err := Changes(t.Context(), []string{root})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(above, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
		t.Error("told of what lies beside the root")
	case <-time.After(200 * time.Millisecond):
	}
	if err := os.MkdirAll(filepath.Join(root, "Audiobooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "the root made")

	settle(changes)
	if err := os.WriteFile(filepath.Join(root, "Audiobooks", "1.mp3"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "a file in it")
}

// A missing root below a folder nobody may read cannot be waited for; the other
// roots are watched all the same.
func TestChangesRootAboveShut(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	root, shut := t.TempDir(), t.TempDir()
	if err := os.Chmod(shut, 0o111); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	changes, err := Changes(t.Context(), []string{filepath.Join(shut, "preview"), root})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "1.mp3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "a file in the other root")
}

// A folder nobody may read is left out; what lies beside it is watched.
func TestChangesUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	root := t.TempDir()
	shut, open := filepath.Join(root, "a"), filepath.Join(root, "b")
	deep := filepath.Join(shut, "Fog", "CD1")
	for _, dir := range []string{deep, open} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	changes, err := Changes(t.Context(), []string{root})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(open, "1.mp3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "a file beside it")

	// Opened, it is watched too, with what lies below.
	settle(changes)
	if err := os.Chmod(shut, 0o755); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "the folder opened")
	settle(changes)
	select {
	case <-changes:
		t.Error("to watch it is a change itself")
	case <-time.After(200 * time.Millisecond):
	}
	if err := os.WriteFile(filepath.Join(deep, "1.mp3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, changes, "a file in the folder opened")
}

// settle waits until the signals of what was done have come.
func settle(changes <-chan struct{}) {
	time.Sleep(200 * time.Millisecond)
	drain(changes)
}

func expect(t *testing.T, changes <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-changes:
	case <-time.After(wait):
		t.Fatalf("no signal for %s", what)
	}
}

func drain(changes <-chan struct{}) {
	select {
	case <-changes:
	default:
	}
}

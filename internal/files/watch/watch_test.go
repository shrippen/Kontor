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

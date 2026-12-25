package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder is found above another by what it is on the disk, not by its name:
// so is one mounted in two places. A link plays the second name here.
func TestSameAbove(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "books/Fog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("books", filepath.Join(base, "other")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		outer, inner string
		want         bool
	}{
		{"books", "other", true},
		{"other", "books/Fog", true},
		{"books", "other/Fog", true},
		{"books/Fog", "other", false},
		{"books", "none", false},
		{"none", "books", false},
	} {
		if got := sameAbove(filepath.Join(base, c.outer), filepath.Join(base, c.inner)); got != c.want {
			t.Errorf("%s above %s: %v", c.outer, c.inner, got)
		}
	}
}

// Load refuses a folder of originals that a second mount point puts into the
// library, or above it. No link tells: the disk alone does.
func TestBackupMountedTwice(t *testing.T) {
	base, config := t.TempDir(), t.TempDir()
	for _, dir := range []string{"in", "media/lib", "trash", "again/backup", "wide"} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	text := strings.ReplaceAll("inbox: B/in\nlibrary: B/media/lib\ntrash: B/trash\nbackup: B/", "B", base)
	real := statDir
	t.Cleanup(func() { statDir = real })

	for name, c := range map[string]struct{ backup, mount, of string }{
		"in the library":    {"again/backup", "again", "media/lib"},
		"above the library": {"wide", "wide", "media"},
	} {
		statDir = func(path string) (os.FileInfo, error) {
			if path == filepath.Join(base, c.mount) {
				path = filepath.Join(base, c.of)
			}
			return real(path)
		}
		if err := os.WriteFile(filepath.Join(config, FileName), []byte(text+c.backup+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(config); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

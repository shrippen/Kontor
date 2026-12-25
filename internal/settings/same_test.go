package settings

import (
	"os"
	"path/filepath"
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

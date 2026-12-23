package repos

import (
	"path/filepath"
	"testing"

	"kontor/internal/db"
)

// A stored mark must be found again; the first one found is stored.
func TestCompareMark(t *testing.T) {
	for _, c := range []struct {
		known, found, stored string
		want                 Identity
	}{
		{"", "", "", LibraryUnmarked},
		{"", "a", "a", LibraryKnown},
		{"a", "a", "a", LibraryKnown},
		{"a", "b", "a", LibraryOther},
		{"a", "", "a", LibraryOther},
	} {
		d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
		if err != nil {
			t.Fatal(err)
		}
		marks := NewMark(d)
		if c.known != "" {
			if err := marks.Set(c.known); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := marks.Compare(c.found); err != nil || got != c.want {
			t.Errorf("%q against %q: %d %v, want %d", c.found, c.known, got, err, c.want)
		}
		if stored, err := marks.Get(); err != nil || stored != c.stored {
			t.Errorf("%q against %q: stored %q %v", c.found, c.known, stored, err)
		}
		d.Close()
	}
}

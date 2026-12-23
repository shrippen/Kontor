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

// Each library has a mark of its own; one mark is not taken for two.
func TestMarkOfLibrary(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	music, books := NewMark(d), NewMark(d).Of("books")
	if err := music.Set("a"); err != nil {
		t.Fatal(err)
	}
	if got, err := books.Get(); err != nil || got != "" {
		t.Errorf("books know %q %v", got, err)
	}
	if got, err := books.Compare("a"); err != nil || got != LibraryOther {
		t.Errorf("the folder of the music as books: %d %v", got, err)
	}
	if got, err := books.Compare("b"); err != nil || got != LibraryKnown {
		t.Errorf("books: %d %v", got, err)
	}
	if got, err := music.Get(); err != nil || got != "a" {
		t.Errorf("music knows %q %v", got, err)
	}
	if got, err := NewMark(d).Of("").Get(); err != nil || got != "a" {
		t.Errorf("the library without a name knows %q %v", got, err)
	}
}

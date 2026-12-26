package repos

import (
	"slices"
	"testing"

	"kontor/internal/testkit"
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
		marks := NewMark(testkit.Database(t))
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
	}
}

// Looking alone stores no mark.
func TestCheckMark(t *testing.T) {
	for _, c := range []struct {
		known, found string
		want         Identity
	}{
		{"", "", LibraryUnmarked},
		{"", "a", LibraryUnmarked},
		{"a", "a", LibraryKnown},
		{"a", "b", LibraryOther},
		{"a", "", LibraryOther},
	} {
		marks := NewMark(testkit.Database(t))
		if c.known != "" {
			if err := marks.Set(c.known); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := marks.Check(c.found); err != nil || got != c.want {
			t.Errorf("%q against %q: %d %v, want %d", c.found, c.known, got, err, c.want)
		}
		if stored, err := marks.Get(); err != nil || stored != c.known {
			t.Errorf("%q against %q: stored %q %v", c.found, c.known, stored, err)
		}
	}
}

// A mark that cannot be read is no library without one.
func TestCheckMarkUnread(t *testing.T) {
	d := testkit.Database(t)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := NewMark(d).Check("a"); err == nil || got != LibraryOther {
		t.Errorf("%d, %v", got, err)
	}
}

// Each library has a mark of its own; one mark is not taken for two.
func TestMarkOfLibrary(t *testing.T) {
	d := testkit.Database(t)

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

// A mark belongs to one library: stored for another, the first loses it.
func TestMarkMoves(t *testing.T) {
	d := testkit.Database(t)

	music, books, novels := NewMark(d), NewMark(d).Of("books"), NewMark(d).Of("novels")
	for mark, library := range map[string]*Mark{"m": music, "b": books} {
		if err := library.Set(mark); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := novels.Holders("b"); err != nil || !slices.Equal(got, []string{"books"}) {
		t.Errorf("holders of b: %v %v", got, err)
	}
	if got, err := novels.Holders("m"); err != nil || !slices.Equal(got, []string{""}) {
		t.Errorf("holders of m: %v %v", got, err)
	}
	if got, err := books.Holders("b"); err != nil || len(got) != 0 {
		t.Errorf("other holders of b: %v %v", got, err)
	}

	if err := novels.Set("b"); err != nil {
		t.Fatal(err)
	}
	for want, library := range map[string]*Mark{"m": music, "": books, "b": novels} {
		if got, err := library.Get(); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", library.name, got, err, want)
		}
	}
}

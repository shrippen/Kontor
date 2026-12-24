package books

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// toldOf sums the hints up: "Ann/Fog: book.asin, book.folder → Ann/Sea".
func toldOf(hints []model.BookHint) string {
	lines := map[string][]string{}
	for _, h := range hints {
		text := string(h.Kind)
		if h.Want != "" {
			text += " → " + h.Want
		}
		if h.Taken {
			text += " taken"
		}
		lines[h.Book.Folder] = append(lines[h.Book.Folder], text)
	}
	var out []string
	for _, folder := range slices.Sorted(maps.Keys(lines)) {
		out = append(out, folder+": "+strings.Join(lines[folder], ", "))
	}
	return strings.Join(out, "\n")
}

// ruled is an empty library with a path rule.
func ruled(t *testing.T) (*Service, string) {
	t.Helper()
	s, lib := fresh(t)
	rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$title/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.shelves[novels].Paths = rules
	return s, lib
}

// What the page says to do must hold for the book it is said of: a folder that
// holds other books is not to be moved as one, and what the inbox refuses is
// not to be put there.
func TestHintsAdvice(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string // file → title
		want  string
	}{
		"two m4b":           {map[string]string{"Ann/Two/1.m4b": "Two", "Ann/Two/2.m4b": "Two"}, "Ann/Two: book.several"},
		"m4b on discs":      {map[string]string{"Ann/Two/CD1/1.m4b": "Two", "Ann/Two/CD2/1.m4b": "Two"}, "Ann/Two: book.several"},
		"m4b beside others": {map[string]string{"Ann/Two/1.m4b": "Two", "Ann/Two/2.mp3": "Two"}, "Ann/Two: book.several"},
		"two kinds, no m4b": {map[string]string{"Ann/Two/1.m4a": "Two", "Ann/Two/2.mp3": "Two"}, "Ann/Two: book.files"},
		"an unreadable one": {map[string]string{"Ann/Two/1.m4a": "Two", "Ann/Two/2.m4a": ""}, "Ann/Two: book.broken"},
		"unreadable m4b":    {map[string]string{"Ann/Two/1.m4b": "Two", "Ann/Two/2.m4b": ""}, "Ann/Two: book.several"},
		"beside books":      {map[string]string{"Ann/1.mp3": "Loose", "Ann/2.mp3": "Loose", "Ann/Sea/1.m4b": "Sea"}, "Ann: book.nested"},
		"far above a book":  {map[string]string{"Ann/1.mp3": "Loose", "Ann/x/y/1.m4b": "Sea"}, "Ann: book.nested\nAnn/x/y: book.folder → Ann/Sea"},
		"in the library":    {map[string]string{"1.m4b": "Top"}, ".: book.nested"},
		"wanted inside":     {map[string]string{"Ann/1.m4b": "Fog"}, "Ann: book.nested"},
		"wanted above":      {map[string]string{"Ann/Fog/x/1.m4b": "Fog"}, "Ann/Fog/x: book.folder → Ann/Fog"},
		"a book below":      {map[string]string{"Ann/x/1.m4b": "Fog", "Ann/Fog/y/1.m4b": "Sea"}, "Ann/Fog/y: book.folder → Ann/Sea\nAnn/x: book.folder → Ann/Fog taken"},
		"one lies there":    {map[string]string{"Ann/x/1.m4b": "Fog", "Ann/Fog/1.m4b": "Sea"}, "Ann/Fog: book.folder → Ann/Sea\nAnn/x: book.folder → Ann/Fog taken"},
	} {
		s, lib := ruled(t)
		for file, title := range c.files {
			if title == "" {
				write(t, filepath.Join(lib, file), "no sound")
				continue
			}
			testkit.Audio(t, filepath.Join(lib, file), model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}, "ASIN": {"B01"}})
		}
		if _, err := s.Scan(t.Context(), novels, atOnce); err != nil {
			t.Fatal(err)
		}
		found, _, err := s.Hints(novels)
		found = slices.DeleteFunc(found, func(h model.BookHint) bool { return h.Kind == model.BookHintCover })
		if got := toldOf(found); err != nil || got != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got, c.want)
		}
	}
}

// Who reads it is in the folder's name: unread, that name is not known.
func TestHintsUnread(t *testing.T) {
	s, lib := ruled(t)
	testkit.Audio(t, filepath.Join(lib, "Ann/x/1.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ASIN": {"B01"}})
	scanned(t, s, Result{Books: 1, Read: 1})
	entry := book(t, s, "Ann/x")
	entry.Again = true
	if err := s.shelves[novels].Books.Put(entry); err != nil {
		t.Fatal(err)
	}
	if found, unread, err := s.Hints(novels); err != nil || len(found) != 0 || unread != 1 {
		t.Errorf("%s, %d not read, %v", toldOf(found), unread, err)
	}
}

// Each thing G-07 names is told of the books that have it, and of no other.
// Looking changes no file.
func TestHints(t *testing.T) {
	s, lib := ruled(t)
	s.UseChapters(&told{})
	add := func(file, author, title, asin string) {
		tags := model.Tags{"ALBUM": {title}, "ARTIST": {author}, "ASIN": {asin}}
		maps.DeleteFunc(tags, func(_ string, values []string) bool { return values[0] == "" })
		testkit.Audio(t, filepath.Join(lib, file), tags)
		write(t, filepath.Join(lib, filepath.Dir(file), "cover.jpg"), string(testkit.Cover(t)))
	}
	add("Ann/Good/a.m4b", "Ann", "Good", "B01")
	write(t, filepath.Join(lib, "Ann/Good/desc.txt"), "Müller")
	add("Ann/Many/1.mp3", "Ann", "Many", "B02")
	add("Ann/Many/2.mp3", "Ann", "Many", "B02")
	add("Ann/Mp3/1.mp3", "Ann", "Mp3", "B03")
	add("Ann/M\u00fc/a.m4b", "Ann", "Mu\u0308", "B04") // looks the same
	add("Ann/None/a.m4b", "Ann", "None", "")
	add("Ann/Old/a.m4b", "Ann", "Old", "B05")
	write(t, filepath.Join(lib, "Ann/Old/desc.txt"), "M\xfcller")
	add("Ann/[Sea]/a.m4b", "Ann", "Sea", "B06")
	add("Ann/Copy/a.m4b", "Ann", "Good", "B07")
	add("Lone/a.m4b", "", "Lone", "B08")
	testkit.Audio(t, filepath.Join(lib, "Ann/Bare/a.m4b"), model.Tags{"ALBUM": {"Bare"}, "ARTIST": {"Ann"}, "ASIN": {"B09"}})
	write(t, filepath.Join(lib, "Ann/Broken/a.m4b"), "no sound")
	before := testkit.Tree(t, lib)
	scanned(t, s, Result{Books: 11, Read: 11})

	hints, unread, err := s.Hints(novels)
	want := `Ann/Bare: book.cover
Ann/Copy: book.folder → Ann/Good taken
Ann/Many: book.files
Ann/Mp3: book.files
Ann/None: book.asin
Ann/Old: book.desc
Ann/[Sea]: book.folder → Ann/Sea
Lone: book.nopath`
	if got := toldOf(hints); err != nil || got != want || unread != 1 {
		t.Errorf("%v, %d not read:\n%s", err, unread, got)
	}
	if !maps.Equal(testkit.Tree(t, lib), before) {
		t.Error("a file changed")
	}

	// Saved in UTF-8, it is told no more.
	write(t, filepath.Join(lib, "Ann/Old/desc.txt"), "Müller")
	scanned(t, s, Result{Books: 11, Read: 2})
	if hints, _, _ = s.Hints(novels); strings.Contains(toldOf(hints), "book.desc") {
		t.Error("still not in UTF-8")
	}
}

// Two books that belong into one folder are in each other's way.
func TestHintsSameWant(t *testing.T) {
	s, lib := ruled(t)
	for i := range 2 {
		testkit.Audio(t, filepath.Join(lib, fmt.Sprintf("Ann/%d/a.m4b", i)), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ASIN": {"B01"}})
	}
	scanned(t, s, Result{Books: 2, Read: 2})
	hints, _, err := s.Hints(novels)
	if got := strings.Count(toldOf(hints), "→ Ann/Fog taken"); err != nil || got != 2 {
		t.Errorf("%v\n%s", err, toldOf(hints))
	}
}

// A book Kontor took in lies where the rules want it and needs nothing.
func TestHintsTakenIn(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	w.stored(t, w.planned(t, fogFolder, fogBook))
	scanned(t, w.Service, Result{Books: 1, Read: 1})
	if hints, unread, err := w.Hints(novels); err != nil || len(hints) != 0 || unread != 0 {
		t.Errorf("a book Kontor took in needs %+v, %d not read, %v", hints, unread, err)
	}
}

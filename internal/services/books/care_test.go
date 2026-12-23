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

// Each thing G-07 names is told of the books that have it, and of no other.
// Looking changes no file.
func TestHints(t *testing.T) {
	s, lib := fresh(t)
	rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$title/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.shelves[novels].Paths = rules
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
	s, lib := fresh(t)
	rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$title/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.shelves[novels].Paths = rules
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

package bookcare

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/books"
	"kontor/internal/services/originals"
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
func ruled(t *testing.T) (*books.Service, string) {
	t.Helper()
	s, lib := fresh(t)
	rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$series/$title/$title", When: map[string]string{"inseries": "1"}}, {Path: "$author/$title/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	s.Library(novels).Paths = rules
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
		"far above a book":  {map[string]string{"Ann/1.mp3": "Loose", "Ann/x/y/1.m4b": "Sea"}, "Ann: book.nested\nAnn/x/y: book.folder → Ann/Sea taken"},
		"in the library":    {map[string]string{"1.m4b": "Top"}, ".: book.nested"},
		"wanted inside":     {map[string]string{"Ann/1.m4b": "Fog"}, "Ann: book.nested"},
		"wanted above":      {map[string]string{"Ann/Fog/x/1.m4b": "Fog"}, "Ann/Fog/x: book.folder → Ann/Fog"},
		"a book below":      {map[string]string{"Ann/x/1.m4b": "Fog", "Ann/Fog/y/1.m4b": "Sea"}, "Ann/Fog/y: book.folder → Ann/Sea\nAnn/x: book.folder → Ann/Fog taken"},
		"below a book":      {map[string]string{"Ann/Fog/1.mp3": "Fog", "Ann/Fog/2.mp3": "Fog", "Ann/Sea/1.m4b": "Fog: Sea"}, "Ann/Fog: book.occupied\nAnn/Sea: book.folder → Ann/Fog/Sea taken"},
		"rules nest them":   {map[string]string{"Ann/Fog/1.mp3": "Fog", "Ann/Fog/2.mp3": "Fog", "Ann/Fog/Sea/1.m4b": "Fog: Sea"}, "Ann/Fog: book.holds"},
		"another in it":     {map[string]string{"Ann/Fog/1.m4b": "Fog", "Ann/Fog/x/1.m4b": "Sea"}, "Ann/Fog: book.holds\nAnn/Fog/x: book.folder → Ann/Sea"},
		"parts of one":      {map[string]string{"Ann/Fog/1/1.mp3": "Fog", "Ann/Fog/1/2.mp3": "Fog", "Ann/Fog/2/1.mp3": "Fog", "Ann/Fog/2/2.mp3": "Fog"}, "Ann/Fog/1: book.occupied, book.folder → Ann/Fog taken\nAnn/Fog/2: book.occupied, book.folder → Ann/Fog taken"},
		"twice":             {map[string]string{"Ann/x/1.mp3": "Fog", "Ann/x/2.mp3": "Fog", "Ann/Fog/1.m4b": "Fog"}, "Ann/x: book.occupied, book.folder → Ann/Fog taken"},
		"belongs, not said": {map[string]string{"Ann/1.mp3": "Loose", "Ann/2.mp3": "Loose", "Bob/x/1.m4b": "Loose"}, "Ann: book.nested\nBob/x: book.folder → Ann/Loose taken"},
		"a name, no UTF-8":  {map[string]string{"Ann/Two/1.mp3": "Two", "Ann/Two/2\xfc.mp3": "Two"}, "Ann/Two: book.name"},
		"one lies there":    {map[string]string{"Ann/x/1.m4b": "Fog", "Ann/Fog/1.m4b": "Sea"}, "Ann/Fog: book.folder → Ann/Sea\nAnn/x: book.folder → Ann/Fog taken"},
	} {
		s, lib := ruled(t)
		for file, title := range c.files {
			if title == "" {
				write(t, filepath.Join(lib, file), "no sound")
				continue
			}
			tags := model.Tags{"ALBUM": {title}, "ARTIST": {"Ann"}, "ASIN": {"B01"}}
			if series, book, ok := strings.Cut(title, ": "); ok {
				tags["SERIES"], tags["ALBUM"] = []string{series}, []string{book}
			}
			made := filepath.Join(lib, filepath.Dir(file), "new"+filepath.Ext(file)) // TagLib writes no name but in UTF-8
			testkit.Audio(t, made, tags)
			if err := os.Rename(made, filepath.Join(lib, file)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Scan(t.Context(), novels, atOnce); err != nil {
			t.Fatal(err)
		}
		found, err := New(s, originals.New(s)).Hints(novels)
		found = slices.DeleteFunc(found, func(h model.BookHint) bool { return h.Kind == model.BookHintCover })
		if got := toldOf(found); err != nil || got != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got, c.want)
		}
	}
}

// unreadOf counts the books Gaps names as not read in full.
func unreadOf(t *testing.T, s *books.Service) int {
	t.Helper()
	gaps, err := New(s, originals.New(s)).Gaps(novels)
	if err != nil {
		t.Fatal(err)
	}
	return len(gaps.Unread)
}

// Who reads it is in the folder's name: unread, that name is not known.
func TestHintsUnread(t *testing.T) {
	s, lib := ruled(t)
	testkit.Audio(t, filepath.Join(lib, "Ann/x/1.m4b"), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ASIN": {"B01"}})
	scanned(t, s, books.Result{Books: 1, Read: 1})
	entry := book(t, s, "Ann/x")
	entry.Again = true
	if err := s.Library(novels).Books.Put(entry); err != nil {
		t.Fatal(err)
	}
	if found, err := New(s, originals.New(s)).Hints(novels); err != nil || len(found) != 0 || unreadOf(t, s) != 1 {
		t.Errorf("%s, %d not read, %v", toldOf(found), unreadOf(t, s), err)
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
	scanned(t, s, books.Result{Books: 11, Read: 11})

	hints, err := New(s, originals.New(s)).Hints(novels)
	want := `Ann/Bare: book.cover
Ann/Copy: book.folder → Ann/Good taken
Ann/Many: book.files
Ann/Mp3: book.files
Ann/None: book.asin
Ann/Old: book.desc
Ann/[Sea]: book.folder → Ann/Sea
Lone: book.nopath`
	if got := toldOf(hints); err != nil || got != want || unreadOf(t, s) != 1 {
		t.Errorf("%v, %d not read:\n%s", err, unreadOf(t, s), got)
	}
	if !maps.Equal(testkit.Tree(t, lib), before) {
		t.Error("a file changed")
	}

	// Saved in UTF-8, it is told no more.
	write(t, filepath.Join(lib, "Ann/Old/desc.txt"), "Müller")
	scanned(t, s, books.Result{Books: 11, Read: 2})
	if hints, _ = New(s, originals.New(s)).Hints(novels); strings.Contains(toldOf(hints), "book.desc") {
		t.Error("still not in UTF-8")
	}
}

// Where a book belongs is told by its tags alone: what its folder says of it
// is a guess.
func TestHintsGuessed(t *testing.T) {
	s, lib := ruled(t)
	for folder, tags := range map[string]model.Tags{"Ann/[Fog]": {"ARTIST": {"Ann"}}, "Ann/[Sea]": {"ALBUM": {"Sea"}}, "Bob/Fog": {"ALBUM": {"[Fog]"}, "ARTIST": {"Ann"}}} {
		tags["ASIN"] = []string{"B01"}
		testkit.Audio(t, filepath.Join(lib, folder, "a.m4b"), tags)
		write(t, filepath.Join(lib, folder, "cover.jpg"), string(testkit.Cover(t)))
	}
	scanned(t, s, books.Result{Books: 3, Read: 3})
	hints, err := New(s, originals.New(s)).Hints(novels)
	if got := toldOf(hints); err != nil || got != "Ann/[Fog]: book.nopath\nAnn/[Sea]: book.nopath\nBob/Fog: book.folder → Ann/[Fog] taken" {
		t.Errorf("%v\n%s", err, got)
	}
}

// Two books that belong into one folder are in each other's way.
func TestHintsSameWant(t *testing.T) {
	s, lib := ruled(t)
	for i := range 2 {
		testkit.Audio(t, filepath.Join(lib, fmt.Sprintf("Ann/%d/a.m4b", i)), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ASIN": {"B01"}})
	}
	scanned(t, s, books.Result{Books: 2, Read: 2})
	hints, err := New(s, originals.New(s)).Hints(novels)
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
	scanned(t, w.Service, books.Result{Books: 1, Read: 1})
	if hints, err := w.Hints(novels); err != nil || len(hints) != 0 || unreadOf(t, w.Service) != 0 {
		t.Errorf("a book Kontor took in needs %+v, %d not read, %v", hints, unreadOf(t, w.Service), err)
	}
}

// A folder is taken when another book lies or belongs there, in it or above it.
func TestTaken(t *testing.T) {
	const elsewhere = "Bob/Sea"
	for name, c := range map[string]struct {
		place string // of the other book
		taken bool
	}{
		"same":           {"Ann/Fog", true},
		"above":          {"Ann", true},
		"below":          {"Ann/Fog/x/y", true},
		"same, one code": {"ANN/fog", true},
		"beside":         {"Ann/Sea", false},
		"like it":        {"Ann/Fog 2", false},
		"the library":    {".", false}, // else a loose file there would hold up all books
	} {
		for how, other := range map[string]spot{
			"lies": {folder: c.place}, "lies, belongs elsewhere": {c.place, elsewhere}, "belongs": {elsewhere, c.place}, "both": {c.place, c.place},
		} {
			for from, folder := range map[string]string{"moves": "Ann/x", "is there": "Ann/Fog", "lies in it": "Ann/Fog/z", "lies above": "Ann"} {
				spots := []spot{{folder, "Ann/Fog"}, other}
				if got := taken(spots); got[0] != c.taken {
					t.Errorf("%s, %s, %s: %v", name, how, from, got[0])
				}
			}
		}
	}
	if taken([]spot{{"Ann/Fog/z", "Ann/Fog"}, {folder: "Bob"}, {}})[0] {
		t.Error("in its own way")
	}
}

// While folders the scan found are not read, or none was looked at yet, no
// advice to move a book is safe: another may lie in it.
func TestHintsPartial(t *testing.T) {
	s, lib := ruled(t)
	for _, file := range []string{"Ann/Loose/1.mp3", "Ann/Loose/2.mp3"} {
		testkit.Audio(t, filepath.Join(lib, file), model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}})
	}
	if !s.Partial(novels) {
		t.Error("whole before the first look")
	}
	scanned(t, s, books.Result{Books: 1, Read: 1})
	testkit.Audio(t, filepath.Join(lib, "Ann/Loose/Sea/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Ann"}})
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := s.Scan(ctx, novels, func(look func() error) error { defer cancel(); return look() }); err == nil {
		t.Fatal("read to the end")
	}
	hints, err := New(s, originals.New(s)).Hints(novels)
	if got := toldOf(hints); err != nil || !s.Partial(novels) || got != "Ann/Loose: book.asin, book.cover" {
		t.Errorf("%v\n%s", err, got)
	}
	scanned(t, s, books.Result{Books: 2, Read: 1})
	if hints, _ = New(s, originals.New(s)).Hints(novels); s.Partial(novels) || !strings.Contains(toldOf(hints), "Ann/Loose: book.nested") {
		t.Errorf("%s", toldOf(hints))
	}
}

// After a scan that failed nobody knows what lies in the folders.
func TestPartialFailed(t *testing.T) {
	s, _ := ruled(t)
	scanned(t, s, books.Result{})
	if s.Partial(novels) {
		t.Error("not whole after a scan")
	}
	if _, err := s.Scan(t.Context(), novels, func(func() error) error { return os.ErrPermission }); err == nil || !s.Partial(novels) {
		t.Errorf("whole after %v", err)
	}
}

// Only what lies in this very folder is in it, not in one with a like name.
func TestHintsLikeNames(t *testing.T) {
	s, lib := ruled(t)
	for i, folder := range []string{"Ann/Fog", "ann/fog/x", "Ann/M\xfcller", "Ann/M\xf6ller/x"} {
		made := filepath.Join(lib, "a.mp3")
		testkit.Audio(t, made, model.Tags{"ALBUM": {fmt.Sprint("Sea ", i)}, "ARTIST": {"Bob"}})
		to := filepath.Join(lib, folder)
		if err := errors.Join(os.MkdirAll(to, 0o755), os.Rename(made, filepath.Join(to, "a.mp3"))); err != nil {
			t.Fatal(err)
		}
	}
	scanned(t, s, books.Result{Books: 4, Read: 4})
	hints, err := New(s, originals.New(s)).Hints(novels)
	if told := toldOf(hints); err != nil || strings.Contains(told, string(model.BookHintNested)) || strings.Contains(told, string(model.BookHintHolds)) {
		t.Errorf("%v\n%q", err, told)
	}
	if got := taken([]spot{{"Ann/x", "Ann/M\xfcller"}, {folder: "ANN/M\xf6ller"}, {"Bob/x", "Bob/M\xfcller"}, {folder: "BOB/M\xfcller"}}); got[0] || !got[2] {
		t.Errorf("taken: %v", got)
	}
}

// The hints of a book are those the upkeep page has for it.
func TestHintsOf(t *testing.T) {
	s, dir := ruled(t)
	for _, folder := range []string{"Ann/Fog", "Bo/Sea"} {
		write(t, dir+"/"+folder+"/a.mp3", "no sound")
	}
	if _, err := s.Scan(t.Context(), s.Names()[0], atOnce); err != nil {
		t.Fatal(err)
	}
	all, err := New(s, originals.New(s)).Hints(s.Names()[0])
	if err != nil || len(all) == 0 {
		t.Fatalf("hints: %+v %v", all, err)
	}
	for _, folder := range []string{"Ann/Fog", "Bo/Sea", "No/Book"} {
		var want []model.HintKind
		for _, hint := range all {
			if hint.Book.Folder == folder {
				want = append(want, hint.Kind)
			}
		}
		got, err := New(s, originals.New(s)).HintsOf(s.Names()[0], folder)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v %v, want %v", folder, got, err, want)
		}
	}
}

// A book that holds the inbox is one more to look after, also if nothing else is amiss.
func TestFoundBlocks(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newIntake(t)
		// An m4b nobody may read: no hint, but it can be any book.
		for _, name := range []string{"Rain", "Sea"} {
			file := w.library() + "/Eve/" + name + "/x.m4b"
			testkit.Audio(t, file, model.Tags{"ALBUM": {name}, "ARTIST": {"Eve"}})
			must(t, os.Chmod(file, 0))
		}
		w.rescan(t)
		w.fog(t)
		w.pass(t)
		if hints, err := w.Hints(novels); err != nil || len(hints) != 0 {
			t.Errorf("%+v, %v", hints, err)
		}
		if found, err := w.Found(); err != nil || found[novels].All != 2 || found[plays].All != 0 {
			t.Errorf("%v, %v", found, err)
		}
		if !strings.Contains(w.Unsure(), "Rain") {
			t.Error("the menu keeps the old number")
		}
	})
}

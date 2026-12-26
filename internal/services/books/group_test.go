package books

import (
	"fmt"
	"strings"
	"testing"

	"kontor/internal/model"
)

// volume is a book of a series, "" for none.
func volume(title, series, part string) model.BookEntry {
	book := model.BookEntry{Folder: title, Book: model.Book{Title: title}}
	if series != "" {
		book.Series = []model.BookSeries{{Name: series, Part: part}}
	}
	return book
}

// The volumes of a series stand together on one page, those of none last, and
// every book is on some page.
func TestGrouped(t *testing.T) {
	list := []model.BookEntry{volume("Alone", "", ""), volume("B2", "Bay", "2"), volume("Lost", "", ""), volume("W10", "Water", "10"), volume("W2", "water", "2"),
		volume("B1", "Bay", "1"), volume("W1", "Water", "1"), volume("More", "", "")}
	for size, want := range map[int]string{
		100: "Bay 2: B1 B2, Water 3: W1 W2 W10,  3: Alone Lost More",
		4:   "Bay 2: B1 B2 | Water 3: W1 W2 W10,  3: Alone | 3: Lost More",
		2:   "Bay 2: B1 B2 | Water 3: W1 W2 W10 | 3: Alone Lost | 3: More",
	} {
		var pages []string
		for _, page := range BySeries(list, "", size) {
			var groups []string
			for _, group := range page {
				line := fmt.Sprintf("%s %d:", group.Series, group.Count)
				for _, book := range group.Books {
					line += " " + book.Title
				}
				groups = append(groups, line)
			}
			pages = append(pages, strings.TrimSpace(strings.Join(groups, ", ")))
		}
		if got := strings.Join(pages, " | "); got != want {
			t.Errorf("by %d:\n%s, want\n%s", size, got, want)
		}
	}
	if got := BySeries(nil, "", 4); len(got) != 0 {
		t.Errorf("no books: %+v", got)
	}
}

// A book knows the volumes around it, not itself, and how many there are.
func TestVolumes(t *testing.T) {
	var list []model.BookEntry
	for i := 12; i > 0; i-- {
		list = append(list, volume(fmt.Sprint("W", i), "Water", fmt.Sprint(i)))
	}
	list = append(list, volume("Alone", "", ""), volume("Lost", "", ""))
	for title, want := range map[string]string{"W1": "[W2 W3 W4 W5] of 11", "W6": "[W4 W5 W7 W8] of 11", "W12": "[W8 W9 W10 W11] of 11", "Alone": "[] of 0"} {
		var book model.BookEntry
		for _, one := range list {
			if one.Title == title {
				book = one
			}
		}
		near, all := volumes(list, book, 4)
		titles := []string{}
		for _, one := range near {
			titles = append(titles, one.Title)
		}
		if got := fmt.Sprintf("%v of %d", titles, all); got != want {
			t.Errorf("%s: %s, want %s", title, got, want)
		}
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
	all, err := NewCare(s).Hints(s.Names()[0])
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
		got, err := NewCare(s).HintsOf(s.Names()[0], folder)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v %v, want %v", folder, got, err, want)
		}
	}
}

// series names the groups of the pages, each with its count and books.
func series(list []model.BookEntry) string {
	var groups []string
	for _, page := range BySeries(list, "", 100) {
		for _, group := range page {
			line := fmt.Sprintf("%s %d:", group.Series, group.Count)
			for _, book := range group.Books {
				line += " " + book.Title
			}
			groups = append(groups, line)
		}
	}
	return strings.Join(groups, ", ")
}

// A series is one however its name is typed: in either Unicode form, with a
// blank at an end, in any case. The most frequent spelling names it. Names
// that are only equal as numbers stay two series, each in one place.
func TestSeriesNames(t *testing.T) {
	const composed, decomposed = "M\u00f6we", "Mo\u0308we"
	for name, one := range map[string]struct {
		list []model.BookEntry
		want string
	}{
		"Unicode forms": {[]model.BookEntry{volume("A", decomposed, "1"), volume("B", composed, "2"), volume("C", composed, "3")}, composed + " 3: A B C"},
		"blanks":        {[]model.BookEntry{volume("A", "sea ", "1"), volume("B", "Sea", "2"), volume("C", "Sea", "3")}, "Sea 3: A B C"},
		"numbers": {[]model.BookEntry{volume("A", "Cycle 1", "1"), volume("B", "Cycle 01", "2"), volume("C", "Cycle 1", "3"), volume("D", "Cycle 01", "4")},
			"Cycle 01 2: B D, Cycle 1 2: A C"},
		"parts": {[]model.BookEntry{volume("E", "Bay", "10"), volume("D", "Bay", "2"), volume("C", "Bay", "1.5"), volume("B", "Bay", "1.25"), volume("A", "Bay", "1")},
			"Bay 5: A B C D E"},
	} {
		if got := series(one.list); got != one.want {
			t.Errorf("%s: %s, want %s", name, got, one.want)
		}
	}

	list := []model.BookEntry{volume("A", decomposed, "1"), volume("B", composed+" ", "2")}
	if near, all := volumes(list, list[0], 4); all != 1 || len(near) != 1 {
		t.Errorf("other volumes: %d", all)
	}
	if got := Find(list, Query{Text: composed}); len(got) != 2 {
		t.Errorf("a search for the series finds %d of 2", len(got))
	}
}

// A search finds a title, an author and a narrator in either Unicode form.
func TestFindForms(t *testing.T) {
	const composed, decomposed = "M\u00f6we", "Mo\u0308we"
	for stored, typed := range map[string]string{decomposed: composed, composed: decomposed} {
		for field, book := range map[string]model.Book{
			"title":    {Title: stored},
			"author":   {Authors: []string{stored}},
			"narrator": {Narrators: []string{stored}},
		} {
			if got := Find([]model.BookEntry{{Folder: "A", Book: book}}, Query{Text: typed}); len(got) != 1 {
				t.Errorf("%s %+q, typed %+q: %d found", field, stored, typed, len(got))
			}
		}
	}
}

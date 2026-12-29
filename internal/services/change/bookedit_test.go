package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

const editedBook = "Ann/Fog"

// shelvedBook is a book on the shelf to edit.
type shelvedBook struct {
	audio  []string
	series []model.BookSeries // further ones, which stay
	beside string             // a file of another book, in a folder below
}

var shelvedBooks = map[string]shelvedBook{
	"m4b":    {audio: []string{"Fog.m4b"}},
	"discs":  {audio: []string{"CD1/1.mp3", "CD2/1.mp3"}},
	"series": {audio: []string{"Fog.m4b"}, series: []model.BookSeries{{Name: "All Books", Part: "7"}}},
	"around": {audio: []string{"Fog.m4b"}, beside: "Sea/b.mp3"},
}

var (
	fogWas = model.Book{Title: "Fog", Authors: []string{"Ann"}, Narrators: []string{"Bob"}, Date: "2020", Description: "Old.",
		Subtitle: "Then", Publisher: "House", Series: []model.BookSeries{{Name: "Weather", Part: "1"}}}
	fogNow = model.Book{Title: "Mist", Authors: []string{"Ann Lee"}, Date: "2021", Description: "New.",
		Subtitle: "Now", Publisher: "Home"}
)

// tracksOf are the audio files of the edited book.
func (w world) tracksOf(t *testing.T, at func(string) model.Place) model.Folder {
	t.Helper()
	found, err := scan.Folder(w.folders, at(""))
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Tracks) > 0 {
		return found
	}
	// The files lie in discs.
	for _, disc := range []string{"CD1", "CD2"} {
		below, err := scan.Folder(w.folders, at(disc))
		if err != nil {
			t.Fatal(err)
		}
		found.Tracks = append(found.Tracks, below.Tracks...)
	}
	return found
}

// editing lays a book on the shelf, with pictures in its files, and plans
// other fields and another cover for it.
func (w world) editing(t *testing.T, book shelvedBook) model.Change {
	t.Helper()
	at := func(name string) model.Place {
		return model.Place{Root: model.RootLibrary, Rel: path.Join(editedBook, name)}
	}
	series, parts := []string{"Weather"}, []string{"1"}
	for _, more := range book.series {
		series, parts = append(series, more.Name), append(parts, more.Part)
	}
	for _, name := range book.audio {
		testkit.Audio(t, w.path(at(name)), model.Tags{"TITLE": {name}, "ALBUM": {"Fog"}, "ARTIST": {"Ann"},
			"COMPOSER": {"Bob"}, "SUBTITLE": {"Then"}, "PUBLISHER": {"House"}, "SERIES": series, "SERIES-PART": parts, "GROUPING": {"Weather #1"}, "MOOD": {"mine"}})
		testkit.Pictures(t, w.path(at(name)), 1)
	}
	if book.beside != "" {
		testkit.Audio(t, w.path(at(book.beside)), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	}
	for _, name := range []string{"desc.txt", "reader.txt", "cover.png", "map.pdf"} {
		if err := os.WriteFile(w.path(at(name)), []byte("was "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	found := w.tracksOf(t, at)
	kept := func(name string) plan.Kept { return plan.Kept{Place: at(name), Sum: w.sum(t, at(name))} }
	now := fogNow
	if book.series != nil {
		now.Series = fogWas.Series
	}
	edit := plan.BookEditing{Folder: editedBook, Was: fogWas, Now: now,
		Texts: []plan.Kept{kept("desc.txt"), kept("reader.txt")}, Covers: []plan.Kept{kept("cover.png")},
		Cover: &plan.Picture{Place: at("cover.jpg"), Content: "a new picture"}}
	for _, track := range found.Tracks {
		if book.beside != "" && track.Place == at(book.beside) {
			continue // of the other book
		}
		edit.Tracks = append(edit.Tracks, plan.Wish{Track: track, Sum: w.sum(t, track.Place)})
	}
	planned, err := plan.EditBook(edit, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := w.good().Preview(planned, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

// checkHouse makes sure subtitle and publisher are the new ones.
func checkHouse(t *testing.T, what string, got model.Book) {
	t.Helper()
	if got.Subtitle != "Now" || got.Publisher != "Home" {
		t.Errorf("%s: %q, %q", what, got.Subtitle, got.Publisher)
	}
}

// checkEdited makes sure the book says what was wished, in tags and texts alike.
func (w world) checkEdited(t *testing.T, what string, book shelvedBook) {
	t.Helper()
	root := filepath.Join(w.folders[model.RootLibrary], editedBook)
	for _, name := range book.audio {
		track, err := scan.Folder(w.folders, model.Place{Root: model.RootLibrary, Rel: path.Join(editedBook, path.Dir(name))})
		if err != nil {
			t.Fatal(err)
		}
		tags, pictures := track.Tracks[0].Tags, track.Tracks[0].Pictures
		title := "Mist"
		if len(book.audio) > 1 {
			title = name // that of a chapter
		}
		got := plan.ReadBook(tags)
		// Of several series both fields and their tags stay.
		var kept []model.BookSeries
		grouped := 0
		if book.series != nil {
			kept, grouped = fogWas.Series, 1
		}
		checkHouse(t, what+": "+name, got)
		if got.Title != "Mist" || !slices.Equal(got.Authors, fogNow.Authors) || got.Narrators != nil || got.Date != "2021" ||
			!slices.Equal(got.Series, kept) || len(tags["GROUPING"]) != grouped || got.Description != "New." || tags["TITLE"][0] != title || tags["MOOD"][0] != "mine" || pictures != 0 {
			t.Errorf("%s: %s: %v, %d pictures", what, name, tags, pictures)
		}
	}
	checkTexts(t, what, root)
	checkBeside(t, what, root, book.beside)
}

// checkBeside makes sure the other book in a folder below says what it did.
func checkBeside(t *testing.T, what, root, file string) {
	t.Helper()
	if file == "" {
		return
	}
	tags, err := scan.Tags(filepath.Join(root, file))
	if err != nil || plan.ReadBook(tags).Title != "Sea" {
		t.Errorf("%s: the other book: %v %v", what, tags, err)
	}
}

// checkTexts makes sure the files beside the sound are the new ones.
func checkTexts(t *testing.T, what, root string) {
	t.Helper()
	files := testkit.Tree(t, root)
	want := []string{"/cover.jpg", "/desc.txt", "/map.pdf"}
	for _, name := range want {
		if files[root+name] == "" {
			t.Errorf("%s: %s is missing: %v", what, name, files)
		}
	}
	for _, name := range []string{"/cover.png", "/reader.txt"} {
		if files[root+name] != "" {
			t.Errorf("%s: %s is still there", what, name)
		}
	}
	if files[root+"/desc.txt"] != model.ContentSum("New.\n") {
		t.Errorf("%s: desc.txt", what)
	}
}

// An edit of a book is one change: applied it says the new in every file, undone
// the very files are back.
func TestEditBookAndUndo(t *testing.T) {
	for name, book := range shelvedBooks {
		w := newShelf(t)
		planned := w.editing(t, book)
		before := w.library(t)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w.checkEdited(t, name, book)
		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Fatalf("%s: undo: %v", name, err)
		}
		if got := w.library(t); !maps.Equal(got, before) {
			t.Errorf("%s: after undo: %v", name, got)
		}
	}
}

// An error at any step takes the edit back; a crash there is repaired. The
// undo keeps the same promises.
func TestEditBookEveryStep(t *testing.T) {
	for name, book := range shelvedBooks {
		for _, how := range append([]testkit.FailHow{testkit.FailError}, crashes...) {
			for at, steps := 0, 1; at < steps; at++ {
				what := fmt.Sprintf("%s, how %d at %d", name, how, at)
				w := newShelf(t)
				planned := w.editing(t, book)
				steps = len(planned.Steps)
				before := w.library(t)

				if how == testkit.FailError {
					if err := w.service(w.failing(at, how, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
						t.Errorf("%s: %v", what, err)
					}
					if got := w.library(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateFailed {
						t.Errorf("%s: %s %v", what, w.state(t, planned.ID), got)
					}
					continue
				}

				crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				w.checkEdited(t, what, book)

				crash(t, func() { _, _ = w.service(w.failing(at, how, nil)).Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: undo: %v", what, err)
				}
				if got := w.library(t); !maps.Equal(got, before) || w.state(t, planned.ID) != model.StateUndone {
					t.Errorf("%s: after undo: %s %v", what, w.state(t, planned.ID), got)
				}
			}
		}
	}
}

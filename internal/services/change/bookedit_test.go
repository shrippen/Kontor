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

// shelvedBooks are the books on the shelf to edit, by their audio files.
var shelvedBooks = map[string][]string{"m4b": {"Fog.m4b"}, "discs": {"CD1/1.mp3", "CD2/1.mp3"}}

var (
	fogWas = model.Book{Title: "Fog", Authors: []string{"Ann"}, Narrators: []string{"Bob"}, Date: "2020", Description: "Old.",
		Series: []model.BookSeries{{Name: "Weather", Part: "1"}}}
	fogNow = model.Book{Title: "Mist", Authors: []string{"Ann Lee"}, Date: "2021", Description: "New."}
)

// editing lays a book on the shelf, with pictures in its files, and plans
// other fields and another cover for it.
func (w world) editing(t *testing.T, audio []string) model.Change {
	t.Helper()
	at := func(name string) model.Place {
		return model.Place{Root: model.RootLibrary, Rel: path.Join(editedBook, name)}
	}
	for _, name := range audio {
		testkit.Audio(t, w.path(at(name)), model.Tags{"TITLE": {name}, "ALBUM": {"Fog"}, "ARTIST": {"Ann"},
			"COMPOSER": {"Bob"}, "SERIES": {"Weather"}, "GROUPING": {"Weather #1"}, "MOOD": {"mine"}})
		testkit.Pictures(t, w.path(at(name)), 1)
	}
	for _, name := range []string{"desc.txt", "reader.txt", "cover.png", "map.pdf"} {
		if err := os.WriteFile(w.path(at(name)), []byte("was "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	found, err := scan.Folder(w.folders, at(""))
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Tracks) == 0 { // the files lie in discs
		for _, disc := range []string{"CD1", "CD2"} {
			below, err := scan.Folder(w.folders, at(disc))
			if err != nil {
				t.Fatal(err)
			}
			found.Tracks = append(found.Tracks, below.Tracks...)
		}
	}
	kept := func(name string) plan.Kept { return plan.Kept{Place: at(name), Sum: w.sum(t, at(name))} }
	edit := plan.BookEditing{Folder: editedBook, Was: fogWas, Now: fogNow,
		Texts: []plan.Kept{kept("desc.txt"), kept("reader.txt")}, Covers: []plan.Kept{kept("cover.png")},
		Cover: &plan.Picture{Place: at("cover.jpg"), Content: "a new picture"}}
	for _, track := range found.Tracks {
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

// checkEdited makes sure the book says what was wished, in tags and texts alike.
func (w world) checkEdited(t *testing.T, what string, audio []string) {
	t.Helper()
	root := filepath.Join(w.folders[model.RootLibrary], editedBook)
	for _, name := range audio {
		track, err := scan.Folder(w.folders, model.Place{Root: model.RootLibrary, Rel: path.Join(editedBook, path.Dir(name))})
		if err != nil {
			t.Fatal(err)
		}
		tags, pictures := track.Tracks[0].Tags, track.Tracks[0].Pictures
		title := "Mist"
		if len(audio) > 1 {
			title = name // that of a chapter
		}
		got := plan.ReadBook(tags)
		if got.Title != "Mist" || !slices.Equal(got.Authors, fogNow.Authors) || got.Narrators != nil || got.Date != "2021" ||
			got.Series != nil || got.Description != "New." || tags["TITLE"][0] != title || tags["MOOD"][0] != "mine" || pictures != 0 {
			t.Errorf("%s: %s: %v, %d pictures", what, name, tags, pictures)
		}
	}
	checkTexts(t, what, root)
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
	for name, audio := range shelvedBooks {
		w := newShelf(t)
		planned := w.editing(t, audio)
		before := w.library(t)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w.checkEdited(t, name, audio)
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
	for name, audio := range shelvedBooks {
		for _, how := range append([]testkit.FailHow{testkit.FailError}, crashes...) {
			for at, steps := 0, 1; at < steps; at++ {
				what := fmt.Sprintf("%s, how %d at %d", name, how, at)
				w := newShelf(t)
				planned := w.editing(t, audio)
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
				w.checkEdited(t, what, audio)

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

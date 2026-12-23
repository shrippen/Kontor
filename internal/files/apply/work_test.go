package apply_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// The tags of a book leave its chapters as they are, and all come back as audiobookshelf
// looks for them.
func TestChaptersStayInBook(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootWork] = t.TempDir()
	from := filepath.Join(folders[model.RootWork], "x.m4b")
	testkit.Audio(t, from, model.Tags{"TITLE": {"old"}, "TVSHOW": {"old"}, "GROUPING": {"old #1"}, "DESCRIPTION": {"old"}})
	tags := plan.BookTags(model.Book{ASIN: "B01", Title: "Sea", Authors: []string{"Ann", "Cy"}, Narrators: []string{"Bob"}, Date: "2021-05-24",
		Series: []model.BookSeries{{Name: "Water", Part: "2.5"}}, Language: "german", Description: strings.Repeat("Wet.\n\n", 9_000)})
	step := model.Step{Kind: model.StepCopy, From: place(model.RootWork, "x.m4b"), To: place(model.RootLibrary, "x.m4b"), After: tags}
	if err := apply.New(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}

	to := filepath.Join(folders[model.RootLibrary], "x.m4b")
	if before, after := chapters(t, from), chapters(t, to); after != before {
		t.Errorf("%q\n%q", before, after)
	}
	got, err := scan.Tags(to)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range tags {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
}

// Of the folder of joined books a step only copies: nothing is written, moved
// or removed there, nor cleared up. Missing, it stops no other step.
func TestWorkOnlyRead(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootWork] = filepath.Join(t.TempDir(), "work")
	w := apply.New(folders, apply.Writable)
	joined := place(model.RootWork, "7/x.m4b")
	in := model.Step{Kind: model.StepCopy, From: joined, To: place(model.RootLibrary, "X/x.m4b")}

	if status, err := w.Status(in); status != apply.Lost || err != nil {
		t.Errorf("missing: %q %v", status, err)
	}
	unlock, err := w.Lock()
	if err != nil {
		t.Fatalf("missing: %v", err)
	}
	unlock()

	testkit.Audio(t, filepath.Join(folders[model.RootWork], joined.Rel), model.Tags{"TITLE": {"One"}})
	half := filepath.Join(folders[model.RootWork], "7", model.OwnPrefix+"x.m4b")
	if err := os.WriteFile(half, []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "y.m4b"), model.Tags{"TITLE": {"One"}})
	before := testkit.Tree(t, folders[model.RootWork])
	for name, step := range map[string]model.Step{
		"move out":  {Kind: model.StepMove, From: joined, To: place(model.RootTrash, "x.m4b")},
		"move in":   {Kind: model.StepMove, From: place(model.RootInbox, "y.m4b"), To: place(model.RootWork, "y.m4b")},
		"copy in":   {Kind: model.StepCopy, From: place(model.RootInbox, "y.m4b"), To: place(model.RootWork, "y.m4b")},
		"copy here": {Kind: model.StepCopy, From: joined, To: place(model.RootWork, "7/y.m4b")},
		"write":     {Kind: model.StepWrite, From: joined, To: joined, FromSum: model.ContentSum("x"), Content: "x"},
	} {
		if err := w.Do(step); err == nil {
			t.Errorf("%s: done", name)
		}
		if err := w.Clean(step); err == nil {
			t.Errorf("%s: cleaned", name)
		}
	}
	if err := errors.Join(w.Do(in), w.Clean(in)); err != nil {
		t.Errorf("copy out: %v", err)
	}
	if after := testkit.Tree(t, folders[model.RootWork]); !maps.Equal(before, after) {
		t.Errorf("work folder: %v", after)
	}
}

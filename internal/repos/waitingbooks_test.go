package repos_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A book that was gone is listed again though a change of it is stuck: the owner has to
// see it there. One on the list is left alone.
func TestWaitingBooksStuck(t *testing.T) {
	d := testkit.Database(t)
	waiting, changes := repos.NewWaitingBooks(d), repos.NewChanges(d).Of("novels")
	book := model.WaitingBook{BookEntry: model.BookEntry{Folder: "auto/Audiobooks/Fog"}, Library: "novels"}
	look := func() repos.Look {
		t.Helper()
		now, err := waiting.Look()
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	puts := func(when string, want bool) {
		t.Helper()
		if done, err := waiting.Put(look(), book, repos.KeepPreview); err != nil || done != want {
			t.Errorf("%s: put %v, %v", when, done, err)
		}
	}

	puts("new", true)
	if done, err := waiting.Gone(look(), book.Folder, time.Now()); err != nil || !done {
		t.Fatalf("gone %v, %v", done, err)
	}
	_, err := changes.Add(model.Change{Kind: model.ChangeImport, Folder: "Fog", State: model.StateStuck, Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: book.Folder + "/1.mp3"}, To: model.Place{Root: model.RootTrash, Rel: "1.mp3"}}}})
	if err != nil {
		t.Fatal(err)
	}
	puts("back, a change is stuck", true)
	puts("on the list, a change is stuck", false)
}

// A change that began after the look, over by now or not, makes the list of
// the files outdated; a preview does not.
func TestWaitingBooksLook(t *testing.T) {
	d := testkit.Database(t)
	waiting, changes := repos.NewWaitingBooks(d), repos.NewChanges(d).Of("novels")
	book := model.WaitingBook{BookEntry: model.BookEntry{Folder: "auto/Audiobooks/Fog"}, Library: "novels"}
	add := func() int64 {
		t.Helper()
		id, err := changes.Add(model.Change{Kind: model.ChangeImport, Folder: "Fog", State: model.StatePlanned, Created: time.Now(), Steps: []model.Step{
			{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: book.Folder + "/1.mp3"}, To: model.Place{Root: model.RootTrash, Rel: "1.mp3"}}}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	look := func() repos.Look {
		t.Helper()
		now, err := waiting.Look()
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	writes := func(when string, at repos.Look, want bool) {
		t.Helper()
		put, err := waiting.Put(at, book, repos.DropPreview)
		if err != nil || put != want {
			t.Errorf("%s: put %v, %v", when, put, err)
		}
		gone, err := waiting.Gone(at, book.Folder, time.Now())
		if err != nil || gone != want {
			t.Errorf("%s: gone %v, %v", when, gone, err)
		}
		if _, err := waiting.Put(look(), book, repos.DropPreview); err != nil {
			t.Fatal(err)
		}
	}

	writes("no change", look(), true)
	first, before := add(), look()
	writes("a preview", before, true)
	for _, state := range []model.ChangeState{model.StateRunning, model.StateFailed, model.StateApplied} {
		if err := changes.SetState(first, state, ""); err != nil {
			t.Fatal(err)
		}
		writes("known, now "+string(state), before, false)
	}
	writes("over before the look", look(), true)

	before = look()
	if err := changes.SetState(add(), model.StateApplied, ""); err != nil {
		t.Fatal(err)
	}
	writes("a new one", before, false)
}

// firstDrafted are the fields of model.Book a draft has named since it is
// stored. Any other may lack in an old draft, or not be read yet, and counts as
// the files have it: it belongs in lateFields.
var firstDrafted = []string{"ASIN", "Title", "Authors", "Narrators", "Series", "Date", "Language", "Genres", "ISBN",
	"Description", "Cover", "CoverBy", "Length"}

// A draft from before the files said what a later field holds follows them.
func TestWaitingDraftLateFields(t *testing.T) {
	waiting := repos.NewWaitingBooks(testkit.Database(t))
	book := model.WaitingBook{BookEntry: model.BookEntry{Folder: "auto/Audiobooks/Fog"}, Library: "novels"}
	put := func() {
		t.Helper()
		look, err := waiting.Look()
		if err == nil {
			_, err = waiting.Put(look, book, repos.KeepPreview)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put()
	err := waiting.Change(book.Folder, func(b *model.WaitingBook) error {
		draft := b.Book.Clean()
		b.Draft = &draft
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Read anew, the files now say something of each later field.
	var late []reflect.StructField
	for _, at := range reflect.VisibleFields(reflect.TypeFor[model.Book]()) {
		if slices.Contains(firstDrafted, at.Name) {
			continue
		}
		if at.Type.Kind() != reflect.String {
			t.Fatalf("%s: a field of a new kind", at.Name)
		}
		late = append(late, at)
		reflect.ValueOf(&book.Book).Elem().FieldByIndex(at.Index).SetString("new")
	}
	put()

	got, err := waiting.Get(book.Folder)
	if err != nil || got.Draft == nil {
		t.Fatal(got.Draft, err)
	}
	for _, at := range late {
		if reflect.ValueOf(*got.Draft).FieldByIndex(at.Index).String() != "new" {
			t.Errorf("%s: the old draft does not follow the files", at.Name)
		}
	}
}

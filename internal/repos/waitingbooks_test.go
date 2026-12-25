package repos_test

import (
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

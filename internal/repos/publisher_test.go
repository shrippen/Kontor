package repos_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A draft stored before subtitle and publisher were fields says nothing of
// them: what the files have counts. One that has them empty says so.
func TestWaitingDraftOfOld(t *testing.T) {
	d := testkit.Database(t)
	waiting := repos.NewWaitingBooks(d)
	book := model.WaitingBook{BookEntry: model.BookEntry{Folder: "auto/b/A",
		Book: model.Book{Subtitle: "A Novel", Publisher: "House"}}, Library: "b"}
	look, err := waiting.Look()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := waiting.Put(look, book, repos.KeepPreview); err != nil {
		t.Fatal(err)
	}
	for draft, want := range map[string]string{`{"Title":"A"}`: "House", `{"Title":"A","Subtitle":"","Publisher":""}`: ""} {
		if _, err := d.Exec("UPDATE waiting_books SET draft = ?", draft); err != nil {
			t.Fatal(err)
		}
		got, err := waiting.Get(book.Folder)
		if err != nil || got.Draft == nil || got.Draft.Publisher != want {
			t.Errorf("%s: %+v %v", draft, got.Draft, err)
		}
	}
}

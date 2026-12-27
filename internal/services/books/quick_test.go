package books

import (
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The hits of all libraries come as one list: a title or author that begins
// with the text first.
func TestQuickBooks(t *testing.T) {
	d := testkit.Database(t)
	var libraries []Library
	for name, book := range map[string]model.Book{
		"novels": {Title: "The Harbour", Authors: []string{"Ann"}},
		"plays":  {Title: "Tides", Authors: []string{"Harbour Jones"}},
	} {
		store := repos.NewBooks(d, name)
		if err := store.Put(model.BookEntry{Folder: "Ann/" + book.Title, Audio: 1, Book: book}); err != nil {
			t.Fatal(err)
		}
		libraries = append(libraries, Library{Name: name, Books: store})
	}

	hits, err := New(libraries).Quick("harbour", 5)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, hit := range hits.Books {
		got = append(got, hit.Title)
	}
	if want := []string{"Tides", "The Harbour"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// A book named just as typed stands before those an author of which begins so.
func TestQuickExactBook(t *testing.T) {
	d := testkit.Database(t)
	store := repos.NewBooks(d, "novels")
	for _, book := range []model.Book{{Title: "A Song", Authors: []string{"Tide Smith"}}, {Title: "Tide", Authors: []string{"Ann"}}} {
		if err := store.Put(model.BookEntry{Folder: "Ann/" + book.Title, Audio: 1, Book: book}); err != nil {
			t.Fatal(err)
		}
	}

	hits, err := New([]Library{{Name: "novels", Books: store}}).Quick("tide", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Books) != 1 || hits.Books[0].Title != "Tide" {
		t.Errorf("%v", hits)
	}
}

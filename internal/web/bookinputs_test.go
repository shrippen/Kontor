package web

import (
	"maps"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/books"
)

// The form has an input for every field of a book, and none for another.
func TestBookInputs(t *testing.T) {
	got := slices.Sorted(maps.Values(bookInputs))
	want := slices.Sorted(maps.Keys(books.Texts(model.Book{})))
	if !slices.Equal(got, want) {
		t.Errorf("inputs %q, fields %q", got, want)
	}
}

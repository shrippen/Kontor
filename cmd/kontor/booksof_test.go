package main

import (
	"slices"
	"testing"

	"kontor/internal/settings"
)

// The music leaves the folder of a library alone in auto and in preview.
func TestBooksOf(t *testing.T) {
	got := booksOf(settings.Settings{Libraries: []settings.Library{{Library: "/audio/Audiobooks"}}})
	if want := []string{"auto/Audiobooks", "preview/Audiobooks"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

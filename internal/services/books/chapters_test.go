package books

import (
	"testing"
	"time"

	"kontor/internal/model"
)

// The names of chapters go into the m4b as the page shows them, on one line.
func TestChapterNames(t *testing.T) {
	book := model.WaitingBook{BookEntry: model.BookEntry{Audio: 1, Files: []model.BookFile{{File: model.File{Name: "1.mp3"}}}, Book: model.Book{Title: "Fog  at\tsea"},
		Chapters: []model.Chapter{{Start: time.Second, Title: "One\x01\r\n  up"}, {Start: 2 * time.Second, Title: "Two"}}}}
	if _, got := (build{book: book}).parts(); titlesOf(got) != "Fog at sea|One up|Two" {
		t.Errorf("%q", titlesOf(got))
	}
	book.Chapters = book.Chapters[:1]
	if got, _ := (build{book: book}).parts(); got[0].Name != "One up" {
		t.Errorf("%q", got[0].Name)
	}
}

package web_test

import (
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Sorted, filtered and paged lists answer. The tests of speed ask for them
// too, but those do not run with the race detector.
func TestListVariants(t *testing.T) {
	d := testkit.Database(t)
	bookFolders[d] = map[string]files.Folders{"novels": testkit.Folders(t)}
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{credit("Ann/One", "Ann", annID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	book := model.BookEntry{Folder: "Bo/Fog", Format: "m4b", Audio: 1,
		Book: model.Book{Title: "Fog", Authors: []string{"Bo"}, Series: []model.BookSeries{{Name: "Water", Part: "2"}}}}
	if err := repos.NewBooks(d, "novels").Put(book); err != nil {
		t.Fatal(err)
	}
	changed(t, d)
	shows, _ := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t))))

	shows("/bibliothek?ansicht=liste&sortierung=artist", "Ann/One")
	shows("/wartung?art=noid", "Ann/One")
	shows("/kuenstler?seite=3", "Vorschläge")
	shows("/verlauf?seite=40")
	shows("/hoerbuecher/novels?sortierung=series&q=fog", "Fog")
}

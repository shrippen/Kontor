package web_test

import (
	"fmt"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	listPage      = 50 // changes of the history and suggested artists on one page
	suggestAlbums = 3  // an artist is suggested from this many albums on
)

// Sorted, filtered and paged lists answer. The tests of speed ask for them
// too, but those do not run with the race detector.
func TestListVariants(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"novels": testkit.Folders(t)})
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{credit("Ann/One", "Ann", annID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	book := model.BookEntry{Folder: "Bo/Fog", Format: "m4b", Audio: 1,
		Book: model.Book{Title: "Fog", Authors: []string{"Bo"}, Series: []model.BookSeries{{Name: "Water", Part: "2"}}}}
	if err := repos.NewBooks(d, "novels").Put(book); err != nil {
		t.Fatal(err)
	}
	// One more change and one more suggestion than a page holds: the first change
	// and the last name stand on the second.
	changed(t, d)
	for range listPage {
		if _, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeImport, State: model.StateApplied, Folder: "Bo/Sea", Created: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var suggested []model.Entry
	for i := range listPage + 1 {
		for n := range suggestAlbums {
			suggested = append(suggested, credit(fmt.Sprintf("New %02d/%d", i, n), fmt.Sprintf("New %02d", i), groupID(100+i), groupID(1000+i*suggestAlbums+n)))
		}
	}
	if err := albums.Put(suggested); err != nil {
		t.Fatal(err)
	}
	shows, _ := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t))))

	shows("/bibliothek?ansicht=liste&sortierung=artist", "Ann/One")
	shows("/wartung?art=noid", "Ann/One")
	shows("/kuenstler?seite=1", `value="`+groupID(100+listPage)+`"`)
	shows("/verlauf?seite=2", `href="/verlauf/1"`)
	shows("/hoerbuecher/novels?sortierung=series&q=fog", "Fog")
}

package web

import (
	"errors"
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
)

// Whose turn each state of a waiting book is, and what its row in the list says.
func TestBookTurn(t *testing.T) {
	const ready, working, yours = model.StageReady, model.StageWorking, model.StageYours
	change := &model.Change{}
	for _, c := range []struct {
		name  string
		book  books.Arrival
		stage model.Stage
		label string
	}{
		{"new", books.Arrival{}, yours, "neu"},
		{"being prepared", books.Arrival{Building: true}, working, "Vorschau wird vorbereitet"},
		{"being stored", books.Arrival{Storing: true, Change: change}, working, "Wird eingelagert"},
		{"Audible asked", books.Arrival{Asking: true}, working, "in Arbeit"},
		{"not readable", books.Arrival{WaitingBook: model.WaitingBook{Problem: model.BookBroken}, Asking: true}, yours, "nicht lesbar"},
		{"stuck", books.Arrival{Open: 1}, yours, "Einlagern hängt"},
		{"failed", books.Arrival{Failed: errors.New("x")}, yours, "hat nicht geklappt"},
		{"preview made", books.Arrival{Change: change, Writes: true}, ready, "Vorschau bereit"},
		{"preview, read-only", books.Arrival{Change: change}, yours, "Vorschau bereit"},
		{"preview, several books", books.Arrival{Change: change, Writes: true, Mix: &books.Mix{}}, yours, "mehrere Bücher?"},
	} {
		if got := c.book.Stage(); got != c.stage {
			t.Errorf("%s: %s, want %s", c.name, got, c.stage)
		}
		var page strings.Builder
		err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: inboxView{Books: []books.Arrival{c.book}}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page.String(), ">"+c.label+"</span>") {
			t.Errorf("%s: no label %q", c.name, c.label)
		}
	}
}

// A preview nobody could check yet says that it takes until a reading is over, and
// names the reading while the music is read.
func TestInboxUncheckedSays(t *testing.T) {
	for _, c := range []struct {
		scan library.Progress
		want string
	}{
		{library.Progress{}, "Während Kontor einliest, geht das erst danach."},
		{library.Progress{Running: true}, "Kontor liest gerade ein;"},
	} {
		var page strings.Builder
		data := inboxView{Results: []inbox.Result{{Found: model.Found{Folder: "preview/x"}, Blocked: inbox.BlockUnchecked}}}
		if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: data, Scan: c.scan}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page.String(), c.want) {
			t.Errorf("running %v: no %q", c.scan.Running, c.want)
		}
	}
}

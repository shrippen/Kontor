package web

import (
	"strings"
	"testing"

	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/services/books"
)

// A row of a book names its library only if there are several.
func TestInboxRowLibrary(t *testing.T) {
	book := books.Arrival{WaitingBook: model.WaitingBook{BookEntry: model.BookEntry{Folder: "auto/Audiobooks/Fog"}, Library: "Novels"}}
	for _, c := range []struct {
		libraries []string
		named     bool
	}{
		{[]string{"Novels"}, false},
		{[]string{"Novels", "Plays"}, true},
	} {
		var page strings.Builder
		data := inboxView{Books: []books.Arrival{book}, Libraries: c.libraries}
		if err := parse()["eingang"].Execute(&page, view{Page: "eingang", Lang: i18n.Lang("de"), Data: data}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(page.String(), "Hörbuch für Novels"); got != c.named {
			t.Errorf("%d libraries: named %v", len(c.libraries), got)
		}
	}
}

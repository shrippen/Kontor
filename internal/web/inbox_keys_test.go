package web_test

import (
	"context"
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// J and K go over every row, books too. Enter opens the row that has the
// focus, and only in an open one asks for the preview (DESIGN.md).
func TestInboxKeysInBrowser(t *testing.T) {
	demand(t)
	a := newArrivals(t)
	testkit.Album(t, a.music, "bootleg/Live", ".flac", 1)
	server, in := serveInbox(t, a.db, library.New(repos.NewAlbums(a.db), repos.NewMark(a.db), a.music, rules(t)), a.music, nil)
	if err := in.Pass(context.Background(), time.Now().Add(2*neverQuiet), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	searchedNow(t, a.db)
	watching(t, in)
	requests := counted(server)
	b := signedIn(t, server, "/eingang")
	b.ready()

	const at = `document.activeElement.dataset.row`
	const rows = `[...document.querySelectorAll("[data-row]")].filter((row) => !row.closest("details:not([open])")).map((row) => row.dataset.row)`
	all, _ := b.eval(rows).([]any)
	if len(all) < 2 {
		t.Fatalf("rows: %v", all)
	}
	for _, want := range all {
		b.key("j", 'J', false)
		if got := b.eval(at); got != want {
			t.Fatalf("J: %v, want %v", got, want)
		}
	}
	b.key("k", 'K', false)
	if got := b.eval(at); got != all[len(all)-2] {
		t.Errorf("K: %v, want %v", got, all[len(all)-2])
	}

	const open = liveRow + `.querySelector("details.actions").open`
	b.eval(liveRow + `.focus()`)
	b.key("Enter", 13, false)
	b.wait(open)
	if got := requests.of("POST /eingang/vorschau"); got != 0 {
		t.Errorf("Enter on a closed row asked for %d previews", got)
	}
	b.key("Enter", 13, false)
	for end := time.Now().Add(browserWait); requests.of("POST /eingang/vorschau") == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Enter in an open row asked for no preview")
		}
	}

	// A book's row has all on its page: Enter opens that.
	b.wait(liveRow + `?.querySelector('form[action="/eingang/einlagern"]')`) // the page is back
	const book = `document.querySelector('[data-row="` + fogArrival + `"]')`
	b.wait(book)
	b.eval(book + `.focus()`)
	b.key("Enter", 13, false)
	b.wait(`location.pathname === "/eingang/hoerbuch"`)
	b.noErrors()
}

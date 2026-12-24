package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// entry is how the menu shows a point with its count, "" for none.
func entry(link, text, count string) string {
	if count != "" {
		count = ` <span class="count">` + count + `</span>`
	}
	return `<a href="` + link + `"><span>` + text + count + `</span></a>`
}

// counts waits until the menu shows these points: on a busy machine a slow
// count holds for a moment (services/menu).
func counts(t *testing.T, server *httptest.Server, want ...string) {
	t.Helper()
	var body string
	lacks := func(part string) bool { return !strings.Contains(body, part) }
	for end := time.Now().Add(writesWait); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, server, "/verlauf", "de"); !slices.ContainsFunc(want, lacks) {
			return
		}
	}
	t.Fatalf("no %q in\n%s", want, body)
}

// The counts add up the music and all audiobooks, are right after a click,
// and none stands beside a point where nothing waits.
func TestMenuCounts(t *testing.T) {
	d := testkit.Database(t)
	bookFolders[d] = map[string]files.Folders{"Novels": testkit.Folders(t), "Plays": testkit.Folders(t)}
	albums, watched, matches := repos.NewAlbums(d), repos.NewWatched(d), repos.NewMatches(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	shows, form := visit(t, server)
	shows("/verlauf", entry("/eingang", "Eingang", ""), entry("/kuenstler", "Neues", ""), entry("/wartung", "Wartung", ""))

	// Two hints of one album (no year, no cover) are one entry.
	if err := albums.Put([]model.Entry{credit("Ann/One", "Ann", annID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Novels", "Plays"} {
		book := model.BookEntry{Folder: "Bo/Fog", Format: "m4b", Audio: 1, Book: model.Book{Title: "Fog", Authors: []string{"Bo"}}}
		if err := repos.NewBooks(d, name).Put(book); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{"auto/fog", "preview/sea"} {
		if err := matches.Set(model.Found{Folder: folder}); err != nil {
			t.Fatal(err)
		}
	}
	if err := watched.Add(model.Watched{ID: annID, Name: "Ann", Kind: model.WatchArtist, Since: "2020-01-01", Kinds: []string{model.KindAlbum}}); err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format(model.DateFormat)
	if err := watched.SetGroups(annID, []model.ReleaseGroup{
		{ID: groupID(1), Title: "One", Type: "Album", FirstDate: today}, // in the library
		{ID: groupID(4), Title: "Open Sea", Type: "Album", FirstDate: today},
		{ID: groupID(6), Title: "Quiet", Type: "Album", FirstDate: today},
		{ID: groupID(5), Title: "Far Shore", Type: "Album", FirstDate: "2999"},
	}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	counts(t, server, entry("/eingang", "Eingang", "2"), entry("/kuenstler", "Neues", "2"), entry("/wartung", "Wartung", "3"))

	form("/kuenstler/ausblenden", url.Values{"id": {groupID(4)}}, http.StatusSeeOther)
	counts(t, server, entry("/kuenstler", "Neues", "1"))
	if body := shows("/hoerbuecher/Plays", `<a href="/hoerbuecher/Plays" aria-current="page">Plays</a>`, `<a href="/hoerbuecher/Novels">Novels</a>`,
		`aria-current="page"><span>Hörbücher</span></a>`); strings.Count(body, "Abmelden") != 1 {
		t.Error("the way out stands on the page more or less than once")
	}
}

// countBudget is what the menu may add to a page while nothing changed.
const countBudget = 5 * time.Millisecond

// With a large catalogue of both kinds the counts are made once, then known.
func TestSpeedCounts(t *testing.T) {
	d := testkit.Database(t)
	bookFolders[d] = map[string]files.Folders{"Novels": testkit.Folders(t)}
	albums, shelf := repos.NewAlbums(d), repos.NewBooks(d, "Novels")
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, credit(fmt.Sprintf("Artist %d/Album %d", i%900, i), "Ann", annID, groupID(i)))
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	for i := range 3 * speedBooks {
		if err := shelf.Put(model.BookEntry{Folder: fmt.Sprintf("Author %d/Book %d", i%200, i), Format: "m4b", Audio: 1}); err != nil {
			t.Fatal(err)
		}
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))

	start := time.Now()
	get(t, server, "/verlauf", "de")
	first := time.Since(start)
	t.Logf("the first page took %v", first)
	within(t, "a page with known counts", countBudget, func() {
		if _, body := get(t, server, "/verlauf", "de"); !strings.Contains(body, `<span class="count">10.000</span>`) {
			t.Error("not every album and book is counted")
		}
	})
}

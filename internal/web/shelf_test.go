package web_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The start page shows what waits and what came in last, music and books
// mixed by time. Without either it says what to do first.
func TestShelfPage(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"Novels": testkit.Folders(t)})
	albums, novels := repos.NewAlbums(d), repos.NewBooks(d, "Novels")
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	shows, _ := visit(t, server)
	lacks := func(body string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if strings.Contains(body, part) {
				t.Errorf("shows %q", part)
			}
		}
	}
	const tiles, strip, spines = `class="next-tiles"`, "Zuletzt eingelagert", `class="spines"`
	lacks(shows("/", "sobald das erste eingelagert", `href="/eingang"`), tiles, strip, spines)

	now := time.Now()
	book := func(folder string, came time.Duration) {
		t.Helper()
		if err := novels.Put(model.BookEntry{Folder: folder, Format: "m4b", Audio: 1, Book: model.Book{Title: folder}}); err != nil {
			t.Fatal(err)
		}
		if came == 0 {
			return // put there by hand
		}
		if _, err := repos.NewChanges(d).Of("Novels").Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StateApplied,
			Title: folder, Folder: folder, Created: now.Add(-came)}); err != nil {
			t.Fatal(err)
		}
	}
	book("Bo/Hand", 0)
	lacks(shows("/", "0 Alben · 1 Hörbuch<", tiles, "Aufzuräumen"), strip, spines, "sobald das erste")

	book("Bo/Tide", 3*time.Hour)
	book("Bo/Fog", time.Hour)
	if err := albums.Put([]model.Entry{credit("Ann/Sea", "Ann", annID, groupID(1)), credit("Ann/Old", "Ann", annID, groupID(2))}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO album_notes (folder, added, source) VALUES ('Ann/Sea', ?, '')", now.Add(-2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	body := shows("/", "2 Alben · 3 Hörbücher", strip, spines)
	_, recent, _ := strings.Cut(body, strip)
	recent, _, _ = strings.Cut(recent, "</section>")
	at := -1
	for _, link := range []string{"/hoerbuecher/Novels/buch/Bo/Fog", "/album/Ann/Sea", "/hoerbuecher/Novels/buch/Bo/Tide"} {
		next := strings.Index(recent, `href="`+link+`"`)
		if next <= at {
			t.Errorf("%s is missing or not in the order of time:\n%s", link, recent)
		}
		at = next
	}
	lacks(recent, "Ann/Old", "Bo/Hand")
	if !strings.Contains(recent, "<small>Bo/Fog</small>") {
		t.Error("a blank square: without a cover the title must show")
	}
}

// Without names in its tags an album or a book goes by its folder, and one of a
// kind is said as one.
func TestShelfNames(t *testing.T) {
	d := testkit.Database(t)
	keep(t, bookFolders, d, map[string]files.Folders{"Novels": testkit.Folders(t)})
	albums := repos.NewAlbums(d)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	nameless := credit("Ann/Sea", "Ann", annID, groupID(1))
	nameless.Album.Artist, nameless.Album.Title, nameless.Album.Year = "", "", 1999
	if err := albums.Put([]model.Entry{nameless}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO album_notes (folder, added, source) VALUES ('Ann/Sea', ?, '')", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewBooks(d, "Novels").Put(model.BookEntry{Folder: "Bo/Tide", Format: "m4b", Audio: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.NewChanges(d).Of("Novels").Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StateApplied,
		Title: "Tide", Folder: "Bo/Tide", Created: time.Now()}); err != nil {
		t.Fatal(err)
	}

	for lang, want := range map[string][]string{
		"de": {`title="Sea" aria-label="Sea"`, `title="Tide" aria-label="Tide"`, "1 Album · 1 Hörbuch<", "1990er: 1 Album zeigen"},
		"en": {`title="Sea" aria-label="Sea"`, "1 album · 1 audiobook<", "1990s: show 1 album\""},
	} {
		_, body := get(t, server, "/", lang)
		for _, part := range want {
			if !strings.Contains(body, part) {
				t.Errorf("%s: no %q in\n%s", lang, part, body)
			}
		}
	}
}

// With nothing stored yet the page leads to the inbox, and names what waits
// there. As nothing was read, it does not claim that all is in order.
func TestShelfEmpty(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "auto/fog", Tries: 1}); err != nil {
		t.Fatal(err)
	}
	shows, _ := visit(t, server)
	const fine = "Alles in Ordnung."
	if body := shows("/", "0 Alben", "1 braucht dich", "sobald das erste eingelagert", "Noch nicht alles eingelesen."); strings.Contains(body, fine) {
		t.Error("all in order, says the tile, but nothing was read")
	}
	if _, err := lib.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if body := shows("/", fine); strings.Contains(body, "Noch nicht alles eingelesen") {
		t.Error("not all read, says the tile, but it is")
	}
}

// Numbers that cannot be counted leave no tiles: they would say that nothing waits.
func TestShelfUncounted(t *testing.T) {
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	if err := repos.NewAlbums(d).Put([]model.Entry{credit("Ann/Sea", "Ann", annID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	shows, _ := visit(t, server)
	const tiles = `class="next-tiles"`
	shows("/", "1 Album<", tiles)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "auto/fog"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE matches SET candidates = 'broken'"); err != nil {
		t.Fatal(err)
	}
	// Asked of a server that has not counted yet: the first one may still hold the
	// numbers of before, as a slow count does for a moment (services/menu).
	other, _ := serveInbox(t, d, lib, folders, nil)
	anew, _ := visit(t, other)
	if body := anew("/", "1 Album<", `class="spines"`); strings.Contains(body, tiles) || strings.Contains(body, "Alles einsortiert.") {
		t.Error("tiles without numbers")
	}
}

// Ten genres show, the rest folds.
func TestStatsGenres(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for i := range 13 {
		for n := range 14 - i { // the first is the most frequent
			one := credit(fmt.Sprintf("Ann/%d-%d", i, n), "Ann", annID, groupID(i*100+n))
			one.Album.Genre = fmt.Sprintf("Genre %02d", i)
			entries = append(entries, one)
		}
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	shows, _ := visit(t, server)
	top, rest, _ := strings.Cut(shows("/auswertung", "Weitere Genres (3)"), "Weitere Genres (3)")
	if !strings.Contains(top, "Genre 09") || strings.Contains(top, "Genre 10") || !strings.Contains(rest, "Genre 12") {
		t.Error("not ten genres before the fold and three in it")
	}
}

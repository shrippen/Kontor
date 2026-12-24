package web_test

import (
	"cmp"
	"errors"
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
	"kontor/internal/services/books"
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

// here is entry for the page it leads to.
func here(link, text, count string) string {
	return strings.Replace(entry(link, text, count), `"><span>`, `" aria-current="page"><span>`, 1)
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
	shows("/verlauf", entry("/eingang", "Eingang", ""), entry("/neues", "Neues", ""), entry("/wartung", "Wartung", ""))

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
	counts(t, server, entry("/eingang", "Eingang", "2"), entry("/neues", "Neues", "2"), entry("/wartung", "Wartung", "3"))

	form("/kuenstler/ausblenden", url.Values{"id": {groupID(4)}}, http.StatusSeeOther)
	counts(t, server, entry("/neues", "Neues", "1"))
	if body := shows("/hoerbuecher/Plays", `<a href="/hoerbuecher/Plays" aria-current="page">Plays</a>`, `<a href="/hoerbuecher/Novels">Novels</a>`,
		`aria-current="page"><span>Hörbücher</span></a>`); strings.Count(body, "Abmelden") != 1 {
		t.Error("the way out stands on the page more or less than once")
	}
}

// What a page says never contradicts its number in the menu: with findings
// in the audiobooks alone the maintenance has something to do, and each page
// names the numbers the menu adds up.
func TestMenuAgrees(t *testing.T) {
	d := testkit.Database(t)
	bookFolders[d] = map[string]files.Folders{"Novels": testkit.Folders(t)}
	albums, watched, matches := repos.NewAlbums(d), repos.NewWatched(d), repos.NewMatches(d)
	folders := testkit.Folders(t)
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	shows, _ := visit(t, server)
	shows("/wartung", "Nichts zu tun", `<a href="/hoerbuecher/Novels/wartung">Hörbücher</a>`)

	if err := repos.NewBooks(d, "Novels").Put(model.BookEntry{Folder: "Bo/Fog", Format: "m4b", Audio: 1}); err != nil {
		t.Fatal(err)
	}
	if body := shows("/wartung", here("/wartung", "Wartung", "1"), `<a href="/hoerbuecher/Novels/wartung">Hörbücher (1)</a>`); strings.Contains(body, "Nichts zu tun") {
		t.Error("nothing to do, says the page, but a book waits")
	}

	if err := albums.Put([]model.Entry{credit("Ann/One", "Ann", annID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	if err := albums.SetLeftovers(map[string]int{"Ann/Scans": 2, "Ann/Rest": 1}); err != nil {
		t.Fatal(err)
	}
	shows("/wartung", here("/wartung", "Wartung", "4"), "Alben (1)", `<a href="/wartung?art=bare#liste">Ordner ohne Musik (2)</a>`, "Hörbücher (1)")

	// One of the two folders is stored already: the page still lists it.
	for _, folder := range []string{"auto/fog", "preview/sea"} {
		if err := matches.Set(model.Found{Folder: folder}); err != nil {
			t.Fatal(err)
		}
	}
	from, to := model.Place{Root: model.RootInbox, Rel: "auto/fog/1.flac"}, model.Place{Root: model.RootLibrary, Rel: "Ann/One/1.flac"}
	if _, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "fog", Folder: "Ann/One", State: model.StateApplied,
		Steps: []model.Step{{Kind: model.StepCopy, From: from, To: to}}}); err != nil {
		t.Fatal(err)
	}
	shows("/eingang", here("/eingang", "Eingang", "1"), "1 Ordner in auto", "schon eingelagert: 1")

	if err := watched.Add(model.Watched{ID: annID, Name: "Ann", Kind: model.WatchArtist, Since: "2020-01-01", Kinds: []string{model.KindAlbum}}); err != nil {
		t.Fatal(err)
	}
	if err := watched.SetGroups(annID, []model.ReleaseGroup{{ID: groupID(4), Title: "Open Sea", Type: "Album", FirstDate: time.Now().Format(model.DateFormat)}}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	shows("/neues", here("/neues", "Neues", "1"), `Erschienen <span class="count">1</span>`)
}

// "Nothing to do" is only said once everything is read; else the page leads to
// where the reason stands.
func TestUpkeepUnread(t *testing.T) {
	d := testkit.Database(t)
	novels := books.New([]books.Library{{Name: "Novels", Folders: testkit.Folders(t), Books: repos.NewBooks(d, "Novels"), Marks: repos.NewMark(d).Of("Novels"), Paths: bookRules()}})
	bookServices[d] = novels
	folders := testkit.Folders(t)
	lib := library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)

	// scan reads one side, or has it fail before the folders are looked at.
	gone := errors.New("gone")
	music := func(end error) {
		t.Helper()
		_, err := lib.ScanWithin(t.Context(), func(scan func() error) error { return cmp.Or(end, scan()) })
		if !errors.Is(err, end) {
			t.Fatal(err)
		}
	}
	audiobooks := func(end error) {
		t.Helper()
		_, err := novels.Scan(t.Context(), "Novels", func(look func() error) error {
			if end != nil {
				return end
			}
			return look()
		})
		if !errors.Is(err, end) {
			t.Fatal(err)
		}
	}
	unread := func(when, link, name string) {
		t.Helper()
		_, body := get(t, server, "/wartung", "de")
		want := `<p>Noch nicht alles eingelesen: Ob etwas zu tun ist, zeigt sich erst danach.</p><a class="btn btn-outline btn-sm" href="` + link + `">` + name + `</a>`
		if !strings.Contains(body, want) || strings.Contains(body, "Nichts zu tun") {
			t.Errorf("%s: no %q in\n%s", when, want, body)
		}
	}
	const care = "/hoerbuecher/Novels/wartung"

	unread("nothing was read yet", "/bibliothek", "Musik")
	music(nil)
	unread("no audiobook was read yet", care, "Novels")
	audiobooks(nil)
	if _, body := get(t, server, "/wartung", "de"); !strings.Contains(body, "Nichts zu tun") || strings.Contains(body, "Noch nicht alles eingelesen") {
		t.Error("all is read, but the page does not say there is nothing to do")
	}
	audiobooks(gone)
	unread("the audiobooks failed", care, "Novels")
	audiobooks(nil)
	if err := repos.NewBooks(d, "Novels").SetShut(model.Shut{"Ann/Sea"}); err != nil {
		t.Fatal(err)
	}
	unread("a folder of the audiobooks is shut", care, "Novels")
	music(gone)
	unread("the music failed", "/bibliothek", "Musik")
}

// A count that fails costs the numbers, not the page: the history with its
// way back must open.
func TestMenuUncounted(t *testing.T) {
	d := testkit.Database(t)
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	if err := repos.NewMatches(d).Set(model.Found{Folder: "auto/fog"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE matches SET candidates = 'broken'"); err != nil {
		t.Fatal(err)
	}
	shows, _ := visit(t, server)
	shows("/verlauf", entry("/eingang", "Eingang", ""))
	if body := shows("/wartung"); strings.Contains(body, "Nichts zu tun") {
		t.Error("nothing to do, says the page, but nobody could count")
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
		folder := fmt.Sprintf("Author %d/Book %d", i%200, i)
		file := model.BookFile{File: model.File{Name: "book.m4b", Changed: time.Unix(int64(1700000000+i), 0)}}
		if err := shelf.Put(model.BookEntry{Folder: folder, Format: "m4b", Audio: 1, Files: []model.BookFile{file}}); err != nil {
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
	// For the start page everything has a day it came in.
	if _, err := d.Exec("INSERT INTO album_notes (folder, added, source) SELECT folder, 1700000000 + rowid, '' FROM albums"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 * speedBooks {
		folder := fmt.Sprintf("Author %d/Book %d", i%200, i)
		if _, err := repos.NewChanges(d).Of("Novels").Add(model.Change{Kind: model.ChangeImport, Origin: model.OriginOwner, State: model.StateApplied,
			Title: folder, Folder: folder, Created: time.Unix(1700000000, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	within(t, "the start page", pageBudget, func() { get(t, server, "/", "de") })
	within(t, "the statistics", pageBudget, func() { get(t, server, "/auswertung", "de") })
}

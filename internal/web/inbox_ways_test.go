package web_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Every way of the inbox with music of each kind: read-only, then writing,
// and with books that wait for each reason.
func TestInboxWays(t *testing.T) {
	a := newArrivals(t)
	matches := repos.NewMatches(a.db)
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	sure := model.Candidate{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Year: 2001, Format: "CD", Tracks: 2, Match: 97, ByFingerprint: true}
	other := model.Candidate{ReleaseID: "rel-2", Title: "Sea (Live)", Artist: "Bo", Tracks: 3, Match: 60}
	rows := []model.Found{
		{Folder: "preview/Sea", Searched: at, Candidates: []model.Candidate{sure, other}},
		{Folder: "preview/Choose", Searched: at, Candidates: []model.Candidate{other}},
		{Folder: "preview/Nothing", Searched: at, Tries: 1},
		{Folder: "preview/Broken", Problem: model.FolderProblem{Kind: model.ProblemOther, Text: "no audio files"}},
		{Folder: "preview/Damaged", Searched: at, Damaged: []model.Damaged{{File: "01.flac", What: model.Cut}}},
		{Folder: "preview/Mixed", Searched: at, Albums: []model.Group{{Name: "Fog", Tracks: 1, Files: "01.flac"}, {Name: "Sea", Tracks: 1, Files: "02.flac"}}},
		{Folder: "prepare/Fog", Searched: at, Tries: 2},
		{Folder: "prepare/Hit", Searched: at, Tries: 1, Candidates: []model.Candidate{sure}},
		{Folder: "bootleg/Live", Searched: at},
	}
	for _, row := range rows {
		testkit.Album(t, a.music, row.Folder, ".flac", 2)
		if err := matches.Set(row); err != nil {
			t.Fatal(err)
		}
	}
	server, in := serveInbox(t, a.db, library.New(repos.NewAlbums(a.db), repos.NewMark(a.db), a.music, rules(t)), a.music, nil)

	got := map[string][]string{}
	page := func(name, path string) {
		t.Helper()
		_, body := get(t, server, path, "de")
		got[name] = ways(t, body)
	}
	page("read-only", "/eingang")
	watching(t, in)
	page("writing", "/eingang")
	page("asked", "/eingang?angenommen=1&uebersprungen=1")
	page("gone", "/eingang?buch=weg")

	for why := range map[model.BookHeld]bool{model.HeldCare: true, model.HeldName: true, model.HeldTags: true, model.HeldLength: true} {
		err := repos.NewWaitingBooks(a.db).Change(fogArrival, func(book *model.WaitingBook) error { book.Auto = &model.BookAuto{Held: why}; return nil })
		if err != nil {
			t.Fatal(err)
		}
		page("held "+string(why), "/eingang")
	}
	keeps(t, "inbox_ways", got)
}

// The ways around an album that is in the library already, before and with a
// preview, and of a folder of several albums.
func TestInboxWaysAlbums(t *testing.T) {
	got := map[string][]string{}
	server, in, d, folders := replaceWorld(t)
	watching(t, in)
	_, body := get(t, server, "/eingang", "de")
	got["there"] = ways(t, body)
	replacePreview(t, d, folders)
	got["planned"] = ways(t, pageHas(t, server, "Papierkorb/"))

	mixed, in := mixedPage(t)
	watching(t, in)
	_, body = get(t, mixed, "/eingang", "de")
	got["mixed"] = ways(t, body)
	keeps(t, "inbox_ways_albums", got)
}

// The ways of the page of a book of the inbox: as found, with what Audible
// says, with a preview, while one is made, and with a problem.
func TestInboxWaysBook(t *testing.T) {
	a := newArrivals(t)
	got := map[string][]string{}
	page := func(name, folder string) {
		t.Helper()
		got[name] = ways(t, a.page(t, arrivalAt("", folder)))
	}
	page("read-only", fogArrival)
	page("loose", "auto/Audiobooks")
	page("apart", "auto/Audiobooks/Sea")
	a.serve(t)
	shop := a.ask(t)
	shop.book.Cover, shop.cover = "https://m.example/f.jpg", testkit.Cover(t)
	page("found", fogArrival)
	form := fogForm()
	a.send(t, "suchen", form)
	page("searched", fogArrival)
	form.Set("treffer", "B000000002")
	a.send(t, "holen", form)
	page("offered", fogArrival)
	form = a.window(t)
	form.Set("angebot", "B000000002")
	form.Set("aus.cover", "audible")
	a.send(t, "uebernehmen", form)
	page("taken", fogArrival)

	if status, _ := postLocation(t, a.server, "/eingang/hoerbuch/vorschau", a.window(t)); status != 303 {
		t.Fatal(status)
	}
	a.idle(fogArrival)
	page("ready", fogArrival)

	const two = "auto/Audiobooks/Two"
	for _, name := range []string{"1.mp3", "2.mp3"} {
		testkit.Audio(t, filepath.Join(a.inbox, two, name), model.Tags{"ALBUM": {"Two"}, "ARTIST": {"Ann"}})
	}
	if err := a.books.Pass(context.Background(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := a.books.AskPreview(two, nil); err != nil {
		t.Fatal(err)
	}
	<-a.joiner.started
	page("building", two)
	_, body := get(t, a.server, "/eingang", "de")
	got["list"] = ways(t, body)
	keeps(t, "inbox_ways_book", got)
}

package web_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Every list of the maintenance leads back, and a page behind the end of a list,
// which got shorter, shows the last one.
func TestUpkeepPaging(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 450)
	for i := range entries {
		entries[i] = model.Entry{Album: model.Album{Folder: fmt.Sprintf("Ann/Fog %03d", i), Artist: "Ann", Title: "Fog", Tracks: 1}, Loudless: true}
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))

	const page = "/wartung?art=cover"
	has(t, server, page+"&ab=200", "Fog%20200", `href="/wartung?art=cover&amp;ab=0#liste">Zurück<`, `href="/wartung?art=cover&amp;ab=400#liste">Weitere<`)
	has(t, server, page+"&ab=9999", `href="/wartung?art=cover&amp;ab=200#liste">Zurück<`)
	if _, body := get(t, server, page+"&ab=9999", "de"); strings.Count(body, `<td data-label="Album">`) != 50 {
		t.Error("behind the end is not the last page")
	}
	if _, body := get(t, server, page, "de"); strings.Contains(body, ">Zurück<") {
		t.Error("back from the first page")
	}
}

// As above, on the page of a run over the loudness.
func TestLoudnessPaging(t *testing.T) {
	var folders []string
	for i := range 60 {
		folders = append(folders, fmt.Sprintf("Ann/Fog %02d", i))
	}
	server, lib := loudAlbums(t, folders...)
	post(t, server, "/wartung/lautheit", map[string][]string{"alle": {"1"}}, "same-origin")
	loudOver(t, lib)

	has(t, server, "/wartung/lautheit?ab=50", `href="/wartung/lautheit?ab=0"`)
	has(t, server, "/wartung/lautheit?ab=999", "Fog%2059", `href="/wartung/lautheit?ab=0"`)
}

// As above, among the doubles, which the service cuts.
func TestDoublesPaging(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	doubled(t, albums, 60)
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))

	has(t, server, "/wartung/doppelte?ab=999", "Gruppen: 60", "data-queue", `href="/wartung/doppelte?ab=0"`)
}

// As above, among the suggestions, when they fill their pages to the last row.
func TestSuggestionsPaging(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for i := range 100 {
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", i)
		for n := range 3 { // enough albums to be suggested
			name := fmt.Sprintf("Artist %03d", i)
			entries = append(entries, credit(fmt.Sprintf("%s/%d", name, n), name, id, groupID(3*i+n)))
		}
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	has(t, server, "/neues/beobachtet?seite=99", `value="Artist 099"`, `href="?seite=0#vorschlaege">Zurück<`)
}

// pageRows is how many entries the long lists show at once (upkeepRows, newsShown).
const pageRows = 200

// As above, among the changed entries.
func TestRevisedPaging(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	for i := range pageRows + 1 {
		folder := fmt.Sprintf("Ann/Fog %03d", i)
		if err := albums.Put([]model.Entry{{Album: model.Album{Folder: folder, ReleaseID: groupID(1)}}}); err != nil {
			t.Fatal(err)
		}
		changes := []model.Revision{{Tag: "LABEL", Is: "a", Now: "b"}}
		if err := albums.SetRevised(folder, groupID(1), changes, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	has(t, server, "/wartung/eintraege", `href="?seite=1">Weiter`)
	has(t, server, "/wartung/eintraege?seite=1", "Fog%20200", `href="?seite=0">Zurück<`, `action="/wartung/eintraege/ausblenden?seite=1"`)

	// Hiding stays on the page it was asked for on.
	_, to := postLocation(t, server, "/wartung/eintraege/ausblenden?seite=1", url.Values{"folder": {"Ann/Fog 000"}})
	if to != "/wartung/eintraege?seite=1" {
		t.Error("hiding leads to", to)
	}
}

// As above, among the releases that are out and those announced.
func TestNewsPaging(t *testing.T) {
	server, watched := newsWorld(t)
	dates := []string{"2000"} // group 1 is in the library
	for i := range pageRows + 2 {
		dates = append(dates, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -i).Format(time.DateOnly))
	}
	soon := len(dates) + 1 // the first announced
	for i := range pageRows + 2 {
		dates = append(dates, time.Date(2998, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(time.DateOnly))
	}
	releases(t, watched, model.ListWhole, dates...)

	for view, c := range map[string]struct {
		path  string
		first int // group of the first of the list
	}{"neu": {"/neues", 2}, "angekuendigt": {"/neues/angekuendigt", soon}} {
		last := c.first + pageRows + 1
		has(t, server, c.path, `href="?seite=1">Weiter`)
		has(t, server, c.path+"?seite=1", `id="`+groupID(last)+`"`, `href="?seite=0">Zurück<`)

		// Hiding goes on at the page of the next one.
		_, to := postLocation(t, server, "/kuenstler/ausblenden", url.Values{"id": {groupID(last - 1)}, "liste": {view}})
		if want := c.path + "?seite=1#" + groupID(last); to != want {
			t.Errorf("hiding leads to %q, want %q", to, want)
		}
	}

	// Fetching too. There is nothing to fetch with here: the form is posted by hand.
	group := groupID(pageRows + 3)
	_, to := postLocation(t, server, "/kuenstler/"+annID+"/holen?seite=1", url.Values{"werk": {group}, "liste": {"neu"}})
	if want := "/neues?seite=1#" + group; to != want {
		t.Errorf("fetching leads to %q, want %q", to, want)
	}
}

// As above, among the foreign files and the empty folders.
func TestFoldersPaging(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	bare := map[string][]model.File{}
	var foreign []model.AlbumFile
	for i := range pageRows + 1 {
		bare[fmt.Sprintf("Bare %03d", i)] = []model.File{}
		foreign = append(foreign, model.AlbumFile{Folder: "Ann/Fog", File: model.File{Name: fmt.Sprintf("%03d.exe", i)}})
	}
	if err := albums.SetTree(bare, nil, foreign); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	const page = "/wartung/ordner?zeige="
	has(t, server, page+"fremde", `href="?seite=1&amp;zeige=fremde">Weiter`)
	has(t, server, page+"fremde&seite=1", "200.exe", `href="?seite=0&amp;zeige=fremde">Zurück<`)
	has(t, server, page+"fremde&art=.exe", `href="?art=.exe&amp;seite=1&amp;zeige=fremde">Weiter`)
	has(t, server, page+"leere", `href="?seite=1&amp;zeige=leere">Weiter`)
	has(t, server, page+"leere&seite=1", "Bare 200/", `href="?seite=0&amp;zeige=leere">Zurück<`)
}

// The tree of a large library is cut too; what stands out stays first, and the
// headings count all.
func TestFolderTreePaging(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := []model.Entry{}
	for i := range pageRows + 1 {
		entries = append(entries, model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %03d/Fog", i)}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	if err := albums.SetTree(map[string][]model.File{"Zoe": {}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	const page = "/wartung/ordner"
	has(t, server, page, "Auffällig: 1", "Zoe/", "Ohne Befund: 201", "Artist 198/", `href="?seite=1">Weiter`)
	has(t, server, page+"?seite=1", "Ohne Befund: 201", "Artist 200/", `href="?seite=0">Zurück<`)
	if _, body := get(t, server, page, "de"); strings.Contains(body, "Artist 200/") {
		t.Error("the first page lists all")
	}

	// More that stand out than one page holds: the second begins with the last.
	empty := map[string][]model.File{}
	for i := range pageRows + 1 {
		empty[fmt.Sprintf("Bare %03d", i)] = []model.File{}
	}
	if err := albums.SetTree(empty, nil, nil); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, server, page+"?seite=1", "de")
	odd, plain := strings.Index(body, "Auffällig: 201"), strings.Index(body, "Ohne Befund: 201")
	last, first := strings.Index(body, "Bare 200/"), strings.Index(body, "Artist 000/")
	if odd < 0 || last < odd || plain < last || first < plain {
		t.Errorf("order of the second page: %d %d %d %d", odd, last, plain, first)
	}
}

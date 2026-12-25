package main

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// forging is a name that would start a line and a column of its own, shown is
// how an answer has it.
const (
	forging = "A\nB\tC"
	shown   = `A\nB\tC`
)

// keptInLine fails unless out has the name n times, and never as it is.
func keptInLine(t *testing.T, what, out string, n int) {
	t.Helper()
	if strings.Count(out, shown) != n || strings.Contains(out, "A\n") || strings.Contains(out, "B\tC") {
		t.Errorf("%s: want %d times %s:\n%s", what, n, shown, out)
	}
}

// ownApp is the app of a config of its own.
func ownApp(t *testing.T) *app {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

// Names of a change stay in their lines.
func TestChangeKeepsLines(t *testing.T) {
	place := model.Place{Root: model.RootLibrary, Rel: forging}
	moved := model.Change{Kind: model.ChangeMove, Library: forging, Note: forging, Folder: forging, Replaces: forging,
		Steps: []model.Step{{Kind: model.StepMove, From: place, To: place,
			Before: map[string][]string{forging: {"x"}}, After: map[string][]string{forging: {"y"}}}}}
	replacing := model.Change{Kind: model.ChangeImport, Library: model.MusicLibrary, Folder: forging, Replaces: forging,
		Joins: []string{"x"}, Steps: []model.Step{{Kind: model.StepWrite, To: place}}}

	// Library, note, both ends of the route, those of the step and its tag;
	// then replaces, joins and the written file.
	for _, c := range []struct {
		change model.Change
		names  int
	}{{moved, 7}, {replacing, 3}} {
		var out bytes.Buffer
		printChange(&out, c.change)
		keptInLine(t, string(c.change.Kind), out.String(), c.names)
	}
}

// Title and library of a change stay in its line of the list.
func TestListKeepsLines(t *testing.T) {
	config(t, testkit.Folders(t), false)
	a := ownApp(t)
	if _, err := repos.NewChanges(a.db).Of(forging).Add(model.Change{Kind: model.ChangeImport, Title: forging, State: model.StatePlanned}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := a.list(&out); err != nil {
		t.Fatal(err)
	}
	keptInLine(t, "changes", out.String(), 2)
}

// What MusicBrainz names a release stays in its line.
func TestSearchKeepsLines(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	config(t, folders, false)

	// The same name as JSON has it, as artist, title and label; an ID of
	// such a shape the driver refuses.
	const inJSON = `A\nB\tC`
	found := strings.NewReplacer(`"name":"Bo"`, `"name":"`+inJSON+`"`, "Fog & Sea", inJSON, "Harbour Records", inJSON).
		Replace(string(readFile(t, "../../internal/drivers/musicbrainz/testdata/search.json")))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release" {
			w.Write([]byte(found))
			return
		}
		http.NotFound(w, r) // no release loads: listed unscored
	}))
	defer srv.Close()

	a := ownApp(t)
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, a.changes, repos.NewMatches(a.db), repos.NewAlbums(a.db), rules, a.queue)

	var out bytes.Buffer
	if err := a.search(t.Context(), &out, "new album"); err != nil {
		t.Fatal(err)
	}
	// Artist, title and label of the first, the title of the second.
	keptInLine(t, "search", out.String(), 4)
}

// Folders as beets and the disk have them stay in their columns.
func TestBeetsKeepsLines(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], forging, "1.flac"), model.Tags{model.TagAlbum: {"Fog"}})
	config(t, folders, false)
	kontor(t, "scan")

	// beets has the folder in another case, and one the disk lacks.
	file := filepath.Join(t.TempDir(), "library.db")
	d, err := sql.Open("sqlite3", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	lower := strings.ToLower(forging)
	if _, err := d.Exec(`
CREATE TABLE albums (id INTEGER PRIMARY KEY, added REAL, albumartist TEXT, album TEXT, year INTEGER, mb_albumid TEXT);
CREATE TABLE items (id INTEGER PRIMARY KEY, path BLOB, album_id INTEGER);
CREATE TABLE album_attributes (entity_id INTEGER, key TEXT, value TEXT);
CREATE TABLE item_attributes (entity_id INTEGER, key TEXT, value TEXT);
INSERT INTO albums VALUES (1, 1, '', 'Fog', 0, NULL), (2, 1, '', 'Fog', 0, NULL);`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO items VALUES (1, cast(? AS BLOB), 1), (2, cast(? AS BLOB), 2)", lower+"/1.flac", forging+" gone/1.flac"); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := ownApp(t).beets(&out, file); err != nil {
		t.Fatal(err)
	}
	// "folder" names the disk's twice and beets' once, shown in lower case.
	got := strings.ReplaceAll(out.String(), `a\nb\tc`, shown)
	if strings.Contains(out.String(), "a\n") {
		t.Errorf("beets: %q", out.String())
	}
	keptInLine(t, "beets", got, 4)
}

// The name of a library of books and of a shut folder stay in their lines.
func TestScanKeepsLines(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	addBooks(t, folders)
	settingsText(t, func(old string) string {
		return strings.Replace(old, "name: "+booksName+",", `name: "A\nB\tC",`, 1)
	})
	var out bytes.Buffer
	if err := ownApp(t).scanAll(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	keptInLine(t, "scan", out.String(), 1)

	out.Reset()
	if err := tellShut(&out, func() (model.Shut, error) { return model.Shut{forging}, nil }); err != nil {
		t.Fatal(err)
	}
	keptInLine(t, "shut", out.String(), 1)
}

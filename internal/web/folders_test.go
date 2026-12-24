package web_test

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The folders of a full library show within the budget, their names as text.
func TestFoldersPage(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)

	// Read while empty, else the page cannot say that a list has nothing.
	folders := testkit.Folders(t)
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(t.Context()); err != nil {
		t.Fatal(err)
	}
	entries := make([]model.Entry, 0, speedAlbums)
	bare := map[string][]model.File{"Bare": {}}
	var foreign []model.AlbumFile
	for i := range speedAlbums {
		folder := fmt.Sprintf("Artist %d/Album %d", i%900, i)
		entry := model.Entry{Album: model.Album{Folder: folder}, Cover: &model.Cover{}} // read in full
		for n := range 12 {
			entry.Others = append(entry.Others, model.File{Name: fmt.Sprintf("%02d.flac", n), Size: 12_345_678})
		}
		entries = append(entries, entry)
		bare[folder+"/Scans"] = []model.File{{Name: "a.jpg", Size: 10}}
		if i%10 == 0 {
			foreign = append(foreign, model.AlbumFile{Folder: folder, File: model.File{Name: "<b>.exe", Size: 999}})
		}
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	if err := albums.SetTree(bare, []string{"Artist 1"}, foreign); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string][]string{
		"/wartung/ordner":                       {`href="/wartung/ordner/Artist%200"`, "Fremde Dateien (700)", "Leere Ordner (1)", "leer</span>"},
		"/wartung/ordner/Artist%200/Album%200":  {`href="/album/Artist%200/Album%200"`, "12,3 MB", "Scans/"},
		"/wartung/ordner/Artist%201":            {"nicht gelesen"},
		"/wartung/ordner?zeige=fremde":          {"&lt;b&gt;.exe", "999 B", "500"},
		"/wartung/ordner?zeige=fremde&art=.exe": {".exe · 700"},
		"/wartung/ordner?zeige=fremde&art=.dsf": {"Nichts gefunden"},
		"/wartung/ordner?zeige=leere":           {"Bare/"},
	} {
		timed(t, server, path)
		_, body := get(t, server, path, "de")
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Errorf("%s: no %q", path, text)
			}
		}
	}
	if code, _ := get(t, server, "/wartung/ordner/Nobody", "de"); code != http.StatusNotFound {
		t.Error("an unknown folder:", code)
	}
}

// What stands out comes first, folders and files alike; the rest follows by
// name without a word on it.
func TestFoldersOddFirst(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for _, folder := range []string{"Ann/Fog", "Bo/Sea", "Yve/Old", "Zoe/Sun"} {
		entries = append(entries, model.Entry{Album: model.Album{Folder: folder}, Others: []model.File{{Name: "01.flac"}, {Name: "zz.exe"}}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	foreign := []model.AlbumFile{{Folder: "Zoe/Sun", File: model.File{Name: "zz.exe"}}}
	if err := albums.SetTree(map[string][]model.File{"Moe": {}}, []string{"Yve/Old"}, foreign); err != nil {
		t.Fatal(err)
	}
	shows, _ := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t))))

	inOrder(t, shows("/wartung/ordner"), "Auffällig: 3", ">Moe/<", ">Yve/<", ">Zoe/<", "Ohne Befund: 2", ">Ann/<", ">Bo/<")
	inOrder(t, shows("/wartung/ordner/Zoe/Sun"), "zz.exe", "01.flac")
	if body := shows("/wartung/ordner/Bo"); strings.Contains(body, "Auffällig") {
		t.Error("a folder with nothing odd says something is")
	}
}

// inOrder checks that a page names all of these, one after the other.
func inOrder(t *testing.T, body string, names ...string) {
	t.Helper()
	at := 0
	for _, name := range names {
		next := strings.Index(body[at:], name)
		if next < 0 {
			t.Errorf("no %q after the one before in %v", name, names)
			return
		}
		at += next + len(name)
	}
}

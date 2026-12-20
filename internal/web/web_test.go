package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
	"kontor/internal/web"
)

// site serves a catalogue of two albums, one with a cover and lyrics.
func site(t *testing.T) *httptest.Server {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	folders := testkit.Folders(t)
	lib := folders[model.RootLibrary]
	testkit.Audio(t, filepath.Join(lib, "Ann/[1994] Fog & Sea/01.flac"), model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"},
		"TITLE": {"Harbour"}, "DATE": {"1994"}, "TRACKNUMBER": {"1"}, "LYRICS": {"[00:12.00]Fog on the water"}})
	testkit.Audio(t, filepath.Join(lib, "Bo/Quiet/01.mp3"), model.Tags{"ALBUM": {"Quiet"}, "ALBUMARTIST": {"Bo"}, "LYRICS": {"[Instrumental]"}})
	cover, err := os.ReadFile("testdata/cover.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := taglib.WriteImage(filepath.Join(lib, "Ann/[1994] Fog & Sea/01.flac"), cover); err != nil {
		t.Fatal(err)
	}

	service := library.New(repos.NewAlbums(d), repos.NewMark(d), folders)
	if _, err := service.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(web.Handler(service))
	t.Cleanup(server.Close)
	return server
}

func get(t *testing.T, server *httptest.Server, path, lang string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
	req.Header.Set("Accept-Language", lang)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestPages(t *testing.T) {
	server := site(t)
	album := "/album/Ann/%5B1994%5D%20Fog%20&%20Sea"
	for _, c := range []struct {
		path, lang string
		want       []string
	}{
		{"/", "de", []string{"2 Alben, 2 Titel", "1990", "ohne Jahr", "Fog &amp; Sea"}},
		{"/?farbe=words", "en", []string{"Colour by", "Synced", "Instrumental"}},
		{"/bibliothek", "de", []string{"2 Alben", "Fog &amp; Sea", "Quiet"}},
		{"/bibliothek?ansicht=liste&texte=instrumental", "de", []string{"1 Alben", "Quiet"}},
		{"/bibliothek?q=fog", "en", []string{"1 albums", "Fog &amp; Sea"}},
		{"/bibliothek?seite=100000000000000000", "de", []string{"2 Alben"}},
		{album, "de", []string{"Harbour", "Mitlaufend"}},
		{album + "?reiter=texte", "de", []string{"0:12", "Fog on the water"}},
		{album + "?reiter=tags", "de", []string{"ALBUMARTIST", "Ann"}},
		{album + "?reiter=dateien", "de", []string{"[1994] Fog &amp; Sea/", "01.flac"}},
	} {
		code, body := get(t, server, c.path, c.lang)
		if code != http.StatusOK {
			t.Errorf("%s: %d", c.path, code)
		}
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q", c.path, want)
			}
		}
	}
}

func TestMissing(t *testing.T) {
	server := site(t)
	for path, want := range map[string]int{
		"/album/Nobody/Nothing":                 http.StatusNotFound,
		"/cover/Bo/Quiet":                       http.StatusNotFound,
		"/cover/Ann/%5B1994%5D%20Fog%20&%20Sea": http.StatusOK,
		"/static/kante/shrippen.css":            http.StatusOK,
	} {
		if code, _ := get(t, server, path, ""); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
}

// speedAlbums is a collection as large as the owner's (6,637 albums).
const speedAlbums = 7000

// pageBudget is the most a page may take at full size (A-05).
const pageBudget = 300 * time.Millisecond

// A page of a full collection answers within the budget.
func TestSpeed(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, model.Entry{
			Album: model.Album{Folder: fmt.Sprintf("Artist %d/[%d] Album %d", i%900, 1960+i%66, i), Artist: fmt.Sprintf("Artist %d", i%900),
				Title: fmt.Sprintf("Album %d", i), Year: 1960 + i%66, Codec: "flac", Tracks: 8 + i%20, Lyrics: i % 12},
			Cover: &model.Cover{Color: "#336699", Thumb: []byte{1}},
		})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(web.Handler(library.New(albums, repos.NewMark(d), testkit.Folders(t))))
	defer server.Close()
	for _, path := range []string{"/", "/?farbe=words", "/bibliothek", "/bibliothek?ansicht=liste&sortierung=artist", "/bibliothek?q=album%2012"} {
		get(t, server, path, "de") // warm up
		start := time.Now()
		if code, _ := get(t, server, path, "de"); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
		// Under the race detector the budget grows; CI also measures without it.
		if took, budget := time.Since(start), pageBudget*raceSlowdown; took > budget {
			t.Errorf("%s took %v, more than %v", path, took, budget)
		}
	}
}

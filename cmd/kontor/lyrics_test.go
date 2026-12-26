package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const albumDir = "Old Artist/[1999] old album"

// redirect sends every request to the fake LRCLIB: wrtag's address is
// fixed.
type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

// fakeLRCLIB answers by title: "old title 1" has synced lyrics, any other
// is unknown, unless status says otherwise for all.
type fakeLRCLIB struct {
	mu     sync.Mutex
	titles []string
	status int
	album  string // what the answers name; "" for the album asked for
}

func (f *fakeLRCLIB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	title := r.URL.Query().Get("track_name")
	f.mu.Lock()
	f.titles = append(f.titles, title)
	f.mu.Unlock()

	switch {
	case f.status != 0:
		w.WriteHeader(f.status)
	case title == "old title 1":
		// Album and length as asked: a sure text, the only kind an import takes.
		album := cmp.Or(f.album, "old album")
		fmt.Fprintf(w, `{"albumName":%q,"duration":%s,"syncedLyrics":"[00:01.00] one"}`, album, r.URL.Query().Get("duration"))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// lyricsApp is an app whose inbox asks the fake, or nobody when on is false.
func lyricsApp(t *testing.T, folders files.Folders, fake *fakeLRCLIB, on bool) *app {
	t.Helper()
	config(t, folders, false)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	to, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	var words prepare.Lyrics
	if on {
		words = songsOf(newLyrics(a.db, a.set, &http.Client{Transport: redirect{to}}), a.set)
	}
	a.newInbox(folders, nil, words, repos.NewMatches(a.db), rules)
	return a
}

func importAlbum(t *testing.T, a *app) int64 {
	t.Helper()
	found, err := a.inbox.Preview(context.Background(), "new album", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(found.Change.ID); err != nil {
		t.Fatal(err)
	}
	return found.Change.ID
}

// lrcsIn lists the .lrc files below dir.
func lrcsIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for name := range testkit.Tree(t, dir) {
		if filepath.Ext(name) == ".lrc" {
			out = append(out, filepath.Base(name))
		}
	}
	slices.Sort(out)
	return out
}

// A found text lands as .lrc next to its track; an unknown song gets no
// file. Undo takes the file to the trash.
func TestImportLyrics(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	a := lyricsApp(t, folders, &fakeLRCLIB{}, true)
	library := filepath.Join(folders[model.RootLibrary], albumDir)

	id := importAlbum(t, a)
	got, err := os.ReadFile(filepath.Join(library, "01.01 - old title 1.lrc"))
	if err != nil || string(got) != "[00:01.00] one" {
		t.Errorf("lyrics: %q, %v", got, err)
	}
	if want := []string{"01.01 - old title 1.lrc"}; !slices.Equal(lrcsIn(t, library), want) {
		t.Errorf("lrc files %v, want %v", lrcsIn(t, library), want)
	}

	if _, err := a.changes.Undo(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "01.01 - old title 1.lrc")); err == nil {
		t.Error("lyrics still in the library after undo")
	}
	if got := lrcsIn(t, folders[model.RootTrash]); len(got) != 1 {
		t.Errorf("in the trash: %v", got)
	}
}

// A text of another album is unsure: an import takes none of it (Y-01).
func TestImportLyricsUnsure(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	a := lyricsApp(t, folders, &fakeLRCLIB{album: "a sampler"}, true)

	importAlbum(t, a)
	if got := lrcsIn(t, folders[model.RootLibrary]); len(got) != 0 {
		t.Errorf("lrc files %v", got)
	}
}

// A track with its own .lrc is not asked for; its file comes along.
func TestImportOwnLyrics(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	own := filepath.Join(folders[model.RootInbox], "new album/track 1.lrc")
	if err := os.WriteFile(own, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &fakeLRCLIB{}
	a := lyricsApp(t, folders, fake, true)

	importAlbum(t, a)
	got, err := os.ReadFile(filepath.Join(folders[model.RootLibrary], albumDir, "01.01 - old title 1.lrc"))
	if err != nil || string(got) != "mine" {
		t.Errorf("lyrics: %q, %v", got, err)
	}
	if want := []string{"old title 2"}; !slices.Equal(fake.titles, want) {
		t.Errorf("asked for %v, want %v", fake.titles, want)
	}
}

// LRCLIB down: the album comes in, without lyrics, after one request.
func TestImportLyricsDown(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 3)
	fake := &fakeLRCLIB{status: http.StatusInternalServerError}
	a := lyricsApp(t, folders, fake, true)
	library := filepath.Join(folders[model.RootLibrary], albumDir)

	importAlbum(t, a)
	if len(fake.titles) != 1 {
		t.Errorf("%d requests to a service that failed, want 1: %v", len(fake.titles), fake.titles)
	}
	if got := lrcsIn(t, library); len(got) != 0 {
		t.Errorf("lrc files %v", got)
	}
	if _, err := os.Stat(filepath.Join(library, "01.02 - old title 2.flac")); err != nil {
		t.Error(err)
	}
}

// One album in two formats in a folder: one .lrc for each name, asked for
// once.
func TestImportLyricsTwoFormats(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	fake := &fakeLRCLIB{}
	a := lyricsApp(t, folders, fake, true)

	importAlbum(t, a)
	if want := []string{"01.01 - old title 1.lrc"}; !slices.Equal(lrcsIn(t, folders[model.RootLibrary]), want) {
		t.Errorf("lrc files %v, want %v", lrcsIn(t, folders[model.RootLibrary]), want)
	}
	if want := []string{"old title 1", "old title 2"}; !slices.Equal(slices.Sorted(slices.Values(fake.titles)), want) {
		t.Errorf("asked for %v, want %v", fake.titles, want)
	}
}

// With lyrics off nobody asks.
func TestImportLyricsOff(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	fake := &fakeLRCLIB{}
	a := lyricsApp(t, folders, fake, false)

	importAlbum(t, a)
	if got := lrcsIn(t, folders[model.RootLibrary]); len(fake.titles) != 0 || len(got) != 0 {
		t.Errorf("asked %v, wrote %v", fake.titles, got)
	}
}

// The setting is on without a line in kontor.yaml.
func TestLyricsDefault(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, true)
	file := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(text), "lyrics: false\n", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if !a.set.Lyrics {
		t.Error("lyrics is off by default")
	}
}

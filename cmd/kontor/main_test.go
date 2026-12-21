package main

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

func config(t *testing.T, folders files.Folders, readOnly bool) {
	t.Helper()
	dir := t.TempDir()
	example, err := os.ReadFile("../../kontor.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The rules of the example, with the folders of the test.
	_, rules, _ := strings.Cut(string(example), "paths:")
	text := fmt.Sprintf("inbox: %s\nlibrary: %s\ntrash: %s\nread_only: %v\npaths:%s",
		folders[model.RootInbox], folders[model.RootLibrary], folders[model.RootTrash], readOnly, rules)
	if err := os.WriteFile(filepath.Join(dir, "kontor.yaml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(configEnv, dir)
	if !readOnly {
		kontor(t, "adopt") // the library is empty
	}
}

func kontor(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(context.Background(), args, &out); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return out.String()
}

// Phase 0: a test album is read, imported and taken back.
func TestAlbumThereAndBack(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	config(t, folders, false)
	library := testkit.Tree(t, folders[model.RootLibrary])

	preview := kontor(t, "preview", "new album")
	if !strings.Contains(preview, "Old Artist/[1999] old album/01.02 - old title 2.mp3") || !strings.Contains(preview, "stays behind: cover.jpg") {
		t.Errorf("preview:\n%s", preview)
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Error("the preview wrote")
	}

	kontor(t, "apply", "1")
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "Old Artist/[1999] old album/01.02 - old title 2.mp3")); err != nil {
		t.Error(err)
	}

	kontor(t, "undo", "1")
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
	if list := kontor(t, "changes"); !strings.Contains(list, "undone") || !strings.Contains(list, "undo\tapplied") {
		t.Errorf("history:\n%s", list)
	}
}

// The same with the tags of a MusicBrainz release.
func TestImportAsRelease(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	config(t, folders, false)

	data, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(data) }))
	defer srv.Close()

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, musicbrainz.New(srv.URL, "test"), a.changes, rules)

	found, err := a.inbox.Preview(context.Background(), "new album", "11111111-2222-3333-4444-555555555555")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(found.Change.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], "Soundtracks/[2018] Night Ferry/01.02  Test Duo - Open Sea.flac")); err != nil {
		t.Error(err)
	}
}

// search asks MusicBrainz with the folder's tags and lists what it found,
// one release a line; nothing in the inbox changes.
func TestSearch(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	config(t, folders, false)
	before := testkit.Tree(t, folders[model.RootInbox])

	data, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}
	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release":
		case "/release/aaaaaaaa-0000-0000-0000-000000000001":
			w.Write([]byte(`{"id":"aaaaaaaa-0000-0000-0000-000000000001","media":[]}`)) // no tracks
			return
		default:
			w.Write(release) // a found release, to compare with the folder
			return
		}
		query = r.URL.Query().Get("query")
		w.Write(data)
	}))
	defer srv.Close()

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, musicbrainz.New(srv.URL, "test"), a.changes, rules)

	var out bytes.Buffer
	if err := a.do(context.Background(), &out, "search", []string{"new album"}); err != nil {
		t.Fatal(err)
	}
	if want := `release:"old album" AND artist:"Old Artist" tracks:2`; query != want {
		t.Errorf("query %s, want %s", query, want)
	}
	for _, want := range []string{
		"aaaaaaaa-0000-0000-0000-000000000001\t100\t",
		"\tAnn & Bo – Fog & Sea\t1994 DE CD, 11 tracks, Harbour Records FS-1",
		"aaaaaaaa-0000-0000-0000-000000000002\t87\t",
		"\tAnn – Fog & Sea\t2001 Digital Media, 13 tracks",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	// Kontor's own score, from the tags, best first: the release that
	// does not load stays, unscored, last.
	if !regexp.MustCompile(`^aaaaaaaa-0000-0000-0000-000000000002\t87\t[1-9]\d* %\t.*\naaaaaaaa-0000-0000-0000-000000000001\t100\t–\t.*, not scored: .*no audio tracks`).MatchString(out.String()) {
		t.Errorf("not scored best first in\n%s", out.String())
	}
	if !maps.Equal(before, testkit.Tree(t, folders[model.RootInbox])) {
		t.Error("the inbox changed")
	}
}

// Equal scores go by the number of tracks: wrtag's score does not count
// a missing or an extra track, so a deluxe edition of 27 would tie with
// the album of 12.
func TestSearchCloserCount(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 13)
	config(t, folders, false)
	data, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}
	release, err := os.ReadFile("../../internal/drivers/musicbrainz/testdata/release.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release" {
			w.Write(data) // 11 tracks first, then 13
			return
		}
		w.Write(release) // the same for both: the same score
	}))
	defer srv.Close()

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, musicbrainz.New(srv.URL, "test"), a.changes, rules)

	var out bytes.Buffer
	if err := a.do(context.Background(), &out, "search", []string{"new album"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "aaaaaaaa-0000-0000-0000-000000000002\t") {
		t.Errorf("the release of 13 tracks not first for 13 files:\n%s", out.String())
	}
}

// An empty answer says so, rather than printing nothing.
func TestSearchNothing(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	config(t, folders, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"releases":[]}`)) }))
	defer srv.Close()

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	a.inbox = inbox.New(folders, musicbrainz.New(srv.URL, "test"), a.changes, rules)

	var out bytes.Buffer
	if err := a.do(context.Background(), &out, "search", []string{"new album"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "no release found\n" {
		t.Errorf("printed %q", out.String())
	}
}

func TestUsage(t *testing.T) {
	config(t, testkit.Folders(t), true)
	for _, args := range [][]string{{}, {"nonsense"}, {"apply"}, {"apply", "x"}, {"nonsense", "1"}, {"preview"}, {"search"}, {"search", "a", "b"}} {
		if err := run(context.Background(), args, &bytes.Buffer{}); err != errUsage {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// The server reads the library when it starts, without kontor scan.
func TestServeScans(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/One/1.flac"), model.Tags{"ALBUM": {"One"}})
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		a.rescan(ctx)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for a.library.Progress().Ended.IsZero() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-stopped

	if p := a.library.Progress(); p.Result.Albums != 1 || p.Err != "" {
		t.Errorf("after start: %+v", p)
	}
}

// A scan that cannot even take the lock, as the library is not there,
// leaves its reason for the pages.
func TestServeScanWithoutLibrary(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if err := os.RemoveAll(folders[model.RootLibrary]); err != nil {
		t.Fatal(err)
	}

	if _, err := a.scan(context.Background()); err == nil {
		t.Fatal("scanned without a library")
	}
	if p := a.library.Progress(); p.Err == "" || p.Ended.IsZero() {
		t.Errorf("progress: %+v", p)
	}
}

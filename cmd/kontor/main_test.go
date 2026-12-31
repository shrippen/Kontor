package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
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
	_, rules, _ := strings.Cut(string(example), "\npaths:")
	text := fmt.Sprintf("inbox: %s\nlibrary: %s\ntrash: %s\nread_only: %v\nlyrics: false\nloudness: false\ntempo: false\nkey: false\ngenres: false\npaths:%s",
		folders[model.RootInbox], folders[model.RootLibrary], folders[model.RootTrash], readOnly, rules)
	if err := os.WriteFile(filepath.Join(dir, "kontor.yaml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	testkit.NewDatabase(t, filepath.Join(dir, dbName))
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
	if !strings.Contains(preview, "Old Artist/[1999] old album/01.02 - old title 2.mp3") || strings.Contains(preview, "stays behind") {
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

// A fresh install that only reads has no trash yet; a preview needs none and
// makes none (#422).
func TestPreviewReadOnlyNoTrash(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	if err := os.Remove(folders[model.RootTrash]); err != nil {
		t.Fatal(err)
	}
	config(t, folders, true)

	if preview := kontor(t, "preview", "new album"); !strings.Contains(preview, "01.02 - old title 2.mp3") {
		t.Errorf("preview:\n%s", preview)
	}
	if _, err := os.Stat(folders[model.RootTrash]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a trash was made: %v", err)
	}
}

// sideAlbum is an album with lyrics, cue sheet, log, cover and files that
// stay behind; the name of each file is its content, but the cover is a
// picture.
func sideAlbum(t *testing.T, folders files.Folders) string {
	t.Helper()
	testkit.Album(t, folders, "new album", ".mp3", 2)
	inbox := filepath.Join(folders[model.RootInbox], "new album")
	if err := os.Remove(filepath.Join(inbox, "cover.jpg")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"track 1.lrc", "album.cue", "rip.log", "Folder.JPG", "notes.txt", "scan.png"} {
		content := []byte(name)
		if name == "Folder.JPG" {
			content = testkit.Cover(t)
		}
		if err := os.WriteFile(filepath.Join(inbox, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return inbox
}

// Lyrics, cue sheet, log and cover come along (E-14); notes and other
// pictures stay in the inbox. Undo takes the copies to the trash.
func TestImportSideFiles(t *testing.T) {
	folders := testkit.Folders(t)
	inbox := sideAlbum(t, folders)
	config(t, folders, false)
	library := testkit.Tree(t, folders[model.RootLibrary])

	preview := kontor(t, "preview", "new album")
	for _, want := range []string{"to library:Old Artist/[1999] old album/cover.jpg", "stays behind: notes.txt", "stays behind: scan.png"} {
		if !strings.Contains(preview, want) {
			t.Errorf("preview lacks %q:\n%s", want, preview)
		}
	}
	// A side file is a plain copy: no tag lines below its step.
	if strings.Count(preview, "stays behind") != 2 || strings.Contains(preview, "cover.jpg\n    ") {
		t.Errorf("preview:\n%s", preview)
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Error("the preview wrote")
	}

	sources, before := contents(t, inbox), testkit.Tree(t, folders[model.RootInbox])
	kontor(t, "apply", "1")
	sideCopies(t, filepath.Join(folders[model.RootLibrary], "Old Artist/[1999] old album"), inbox, sources)

	kontor(t, "undo", "1")
	if got := testkit.Tree(t, folders[model.RootInbox]); !maps.Equal(got, before) {
		t.Errorf("inbox differs: %v", got)
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("library differs: %v", got)
	}
	var kept int
	for name := range testkit.Tree(t, folders[model.RootTrash]) {
		if slices.Contains([]string{".lrc", ".cue", ".log", ".jpg"}, filepath.Ext(name)) {
			kept++
		}
	}
	// The originals went back; only the copies are left there.
	if kept != 4 {
		t.Errorf("%d side files in the trash", kept)
	}
}

// sideCopies checks the album folder after the import of sideAlbum: what
// came along, byte for byte, what did not, and only that left the inbox.
func sideCopies(t *testing.T, album, inbox string, sources map[string][]byte) {
	t.Helper()
	for name, from := range map[string]string{"01.01 - old title 1.lrc": "track 1.lrc", "album.cue": "album.cue", "rip.log": "rip.log", "cover.jpg": "Folder.JPG"} {
		got, err := os.ReadFile(filepath.Join(album, name))
		if err != nil || !bytes.Equal(got, sources[from]) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"notes.txt", "scan.png"} {
		if _, err := os.Stat(filepath.Join(album, name)); err == nil {
			t.Errorf("%s came along", name)
		}
	}
	for _, name := range []string{"notes.txt", "scan.png"} {
		if _, err := os.Stat(filepath.Join(inbox, name)); err != nil {
			t.Errorf("source %s: %v", name, err)
		}
	}
	for _, name := range []string{"Folder.JPG", "track 1.lrc", "album.cue", "rip.log"} {
		if _, err := os.Stat(filepath.Join(inbox, name)); !os.IsNotExist(err) {
			t.Errorf("source %s stayed: %v", name, err)
		}
	}
}

// contents reads the files of a folder by name.
func contents(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, entry := range entries {
		if !entry.IsDir() {
			out[entry.Name()] = readFile(t, filepath.Join(dir, entry.Name()))
		}
	}
	return out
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
	a.newInbox(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, repos.NewMatches(a.db), rules)

	found, err := a.inbox.Preview(context.Background(), "new album", "11111111-2222-3333-4444-555555555555", model.OriginOwner)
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
	a.newInbox(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, repos.NewMatches(a.db), rules)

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
	a.newInbox(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, repos.NewMatches(a.db), rules)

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
	a.newInbox(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, repos.NewMatches(a.db), rules)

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
	waitFor(t, "the scan at the start", func() bool { return !a.library.Progress().Ended.IsZero() })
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

// The run searches an album in auto and preview once nothing was written
// for a minute, and again only when it changed; bootleg is never searched,
// a gone folder is forgotten.
func TestRefreshInbox(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "auto/new album", ".flac", 13)
	testkit.Album(t, folders, "preview/other", ".flac", 2)
	testkit.Album(t, folders, "bootleg/live", ".flac", 2)
	config(t, folders, false)
	searches := 0
	srv := counting(t, &searches)

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(a.db)
	a.newInbox(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, matches, rules)
	ctx := context.Background()

	// Just written: not yet.
	if err := a.inbox.Pass(ctx, time.Now(), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if searches != 0 {
		t.Errorf("searched %d folders still being written", searches)
	}

	later := time.Now().Add(2 * time.Minute)
	if err := a.inbox.Pass(ctx, later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	found := stored(t, matches)
	if got := slices.Sorted(maps.Keys(found)); !slices.Equal(got, []string{"auto/new album", "bootleg/live", "preview/other"}) {
		t.Errorf("stored %v", got)
	}
	listedOnly(t, found["bootleg/live"])
	if c := found["auto/new album"].Candidates; len(c) == 0 || c[0].Match == 0 {
		t.Errorf("no scored release: %+v", c)
	}

	// Unchanged: no new search. Gone: forgotten.
	if err := os.RemoveAll(filepath.Join(folders[model.RootInbox], "preview/other")); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.Pass(ctx, later.Add(time.Minute), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if searches != 2 {
		t.Errorf("%d searches, want 2", searches)
	}
	found = stored(t, matches)
	if _, ok := found["preview/other"]; ok || len(found) != 2 {
		t.Errorf("stored %v", slices.Sorted(maps.Keys(found)))
	}
}

// counting answers like MusicBrainz and counts the searches.
func counting(t *testing.T, searches *int) *httptest.Server {
	t.Helper()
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
			*searches++
			w.Write(data)
			return
		}
		w.Write(release)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func stored(t *testing.T, matches *repos.Matches) map[string]model.Found {
	t.Helper()
	found, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A copy that keeps the files' times (rsync -a, cp -p) is still being
// written: the run waits, and searches again once more files came.
func TestRefreshKeptTimes(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	searches := 0
	a, matches := refresher(t, folders, counting(t, &searches))
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	copied := func(from, to int) {
		for i := from; i <= to; i++ {
			path := filepath.Join(folders[model.RootInbox], "auto/copy", fmt.Sprintf("%02d.flac", i))
			testkit.Audio(t, path, model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {fmt.Sprint(i)}})
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx := context.Background()

	copied(1, 3)
	if err := a.inbox.Pass(ctx, time.Now(), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if searches != 0 {
		t.Fatal("searched a copy still running")
	}
	if err := a.inbox.Pass(ctx, time.Now().Add(2*time.Minute), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	copied(4, 13)
	if err := a.inbox.Pass(ctx, time.Now().Add(2*time.Minute), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if searches != 2 {
		t.Errorf("%d searches, want 2: the rest of the copy not searched", searches)
	}
	if len(stored(t, matches)) != 1 {
		t.Error("not stored")
	}
}

// A busy MusicBrainz while scoring stores nothing, so the next round
// tries again; a folder that cannot be read keeps its reason and is not
// read every round.
func TestRefreshBusy(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "auto/new album", ".flac", 13)
	config(t, folders, false)
	one := firstRelease(t)
	busy := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/release":
			w.Write(one)
		case busy:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Write(readFile(t, "../../internal/drivers/musicbrainz/testdata/release.json"))
		}
	}))
	t.Cleanup(srv.Close)
	a, matches := refresher(t, folders, srv)
	later := time.Now().Add(2 * time.Minute)

	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if found := stored(t, matches); len(found) != 0 {
		t.Fatalf("stored while busy: %+v", found)
	}
	busy = false
	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if c := stored(t, matches)["auto/new album"].Candidates; len(c) != 1 || c[0].Unscored != "" {
		t.Errorf("not scored after the service came back: %+v", c)
	}
}

func refresher(t *testing.T, folders files.Folders, srv *httptest.Server) (*app, *repos.Matches) {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	rules, err := readRules(a.set)
	if err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(a.db)
	a.newInbox(folders, testkit.Unpaced(musicbrainz.New(srv.URL, "test")), nil, matches, rules)
	return a, matches
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// firstRelease is a search answer with only its first release.
func firstRelease(t *testing.T) []byte {
	t.Helper()
	var answer map[string]any
	if err := json.Unmarshal(readFile(t, "../../internal/drivers/musicbrainz/testdata/search.json"), &answer); err != nil {
		t.Fatal(err)
	}
	answer["releases"] = answer["releases"].([]any)[:1]
	data, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A folder that cannot be read keeps its reason and is not read again
// until it changes.
func TestRefreshUnreadable(t *testing.T) {
	folders := testkit.Folders(t)
	bad := filepath.Join(folders[model.RootInbox], "auto/bad/01.flac")
	if err := os.MkdirAll(filepath.Dir(bad), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("not audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	config(t, folders, false)
	searches := 0
	a, matches := refresher(t, folders, counting(t, &searches))

	if err := a.inbox.Pass(context.Background(), time.Now().Add(2*time.Minute), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if found := stored(t, matches)["auto/bad"]; !found.Problem.Any() {
		t.Errorf("no reason stored: %+v", found)
	}
}

// A MusicBrainz that refuses for a while (403) is no reason of the
// folder's: the next round searches again.
func TestRefreshRefused(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "auto/new album", ".flac", 13)
	config(t, folders, false)
	refused := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case refused:
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/release":
			w.Write(firstRelease(t))
		default:
			w.Write(readFile(t, "../../internal/drivers/musicbrainz/testdata/release.json"))
		}
	}))
	t.Cleanup(srv.Close)
	a, matches := refresher(t, folders, srv)
	later := time.Now().Add(2 * time.Minute)

	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	refused = false
	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if found := stored(t, matches)["auto/new album"]; len(found.Candidates) != 1 || found.Problem.Any() {
		t.Errorf("not searched again: %+v", found)
	}
}

// A MusicBrainz that refuses one release (403) while scoring leaves the
// folder to be searched again, not an unscored match for good.
func TestRefreshScoreRefused(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "auto/new album", ".flac", 13)
	config(t, folders, false)
	refused := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/release":
			w.Write(firstRelease(t))
		case refused:
			w.WriteHeader(http.StatusForbidden)
		default:
			w.Write(readFile(t, "../../internal/drivers/musicbrainz/testdata/release.json"))
		}
	}))
	t.Cleanup(srv.Close)
	a, matches := refresher(t, folders, srv)
	later := time.Now().Add(2 * time.Minute)

	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	refused = false
	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	if c := stored(t, matches)["auto/new album"].Candidates; len(c) != 1 || c[0].Unscored != "" {
		t.Errorf("not scored again: %+v", c)
	}
}

// listedOnly checks that a bootleg is listed, not searched (E-03).
func listedOnly(t *testing.T, b model.Found) {
	t.Helper()
	if len(b.Candidates) != 0 || b.Problem.Any() {
		t.Errorf("bootleg searched: %+v", b)
	}
}

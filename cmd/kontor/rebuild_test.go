package main

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/auth"
	"kontor/internal/testkit"
)

const rebuildPassword = "harbour lights"

// catalogued is a config with a scanned library of music and one of books.
func catalogued(t *testing.T) (folders, books files.Folders) {
	t.Helper()
	folders = testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/[1994] Fog & Sea/01.flac"),
		model.Tags{"ALBUM": {"Fog & Sea"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Harbour"}, "DATE": {"1994"}})
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Bo/Quiet/01.mp3"), model.Tags{"ALBUM": {"Quiet"}, "ALBUMARTIST": {"Bo"}})
	config(t, folders, false)
	books = addBooks(t, folders)
	testkit.Audio(t, filepath.Join(books[model.RootLibrary], "Cy/Tide/Tide.mp3"), model.Tags{"ALBUM": {"Tide"}, "ARTIST": {"Cy"}})
	kontor(t, "scan")
	return folders, books
}

// onDatabase runs statements on the database of the test.
func onDatabase(t *testing.T, do func(*sql.DB)) {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	do(a.db)
}

func run1(t *testing.T, d *sql.DB, query string) {
	t.Helper()
	if _, err := d.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// count is the one number a query gives.
func count(t *testing.T, d *sql.DB, query string) (n int) {
	t.Helper()
	if err := d.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// shownPages are pages that show what the catalogue holds.
var shownPages = []string{"/", "/bibliothek", "/bibliothek?ansicht=liste", "/auswertung", "/wartung",
	"/album/Ann/%5B1994%5D%20Fog%20&%20Sea", "/album/Ann/%5B1994%5D%20Fog%20&%20Sea?reiter=tags",
	"/album/Bo/Quiet?reiter=dateien", "/hoerbuecher/books", "/hoerbuecher/books/buch/Cy/Tide", "/wartung/eintraege", "/wartung/ordner"}

// pageStamps mark the moment a page was read, which may differ.
var pageStamps = regexp.MustCompile(`data-stand="[^"]*"`)

// pagesNow asks a fresh server for every one of shownPages.
func pagesNow(t *testing.T) map[string]string {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if err := a.auth.SetPassword(rebuildPassword); err != nil {
		t.Fatal(err)
	}
	pulse := repos.NewPulse(a.db)
	defer pulse.Close()
	server := httptest.NewServer(a.pages(pulse))
	defer server.Close()

	token, err := a.auth.SignIn(auth.Sender{Name: "test"}, rebuildPassword)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, path := range shownPages {
		req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: token})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, res.StatusCode, err)
		}
		out[path] = pageStamps.ReplaceAllString(string(body), "")
	}
	return out
}

// After a rebuild every page is as before, though the catalogue was wrong in
// between, and what only Kontor knows is still there (A-04).
func TestRebuild(t *testing.T) {
	catalogued(t)
	before := pagesNow(t)

	onDatabase(t, func(d *sql.DB) {
		run1(t, d, "UPDATE albums SET title = 'Wrong', tracks = 9")
		run1(t, d, "DELETE FROM covers")
		run1(t, d, "UPDATE books SET title = 'Wrong'")
		run1(t, d, "INSERT INTO album_notes (folder, added, source) VALUES ('Bo/Quiet', 0, 'mine')")
		run1(t, d, "INSERT INTO watched (artist_id, name, since, kinds, added) VALUES ('a', 'Ann', '2020-01-01', '[]', 0)")
		run1(t, d, "INSERT INTO revised (folder, asked, due, changes) VALUES ('Bo/Quiet', 1, 9999999999, '[]')")
		run1(t, d, "INSERT INTO checked (folder, name, size, changed, damage) SELECT folder, name, size, changed, '' FROM files")
		run1(t, d, "INSERT INTO kept_fields (folder, tag) VALUES ('Bo/Quiet', 'TITLE')")
		run1(t, d, "INSERT INTO track_notes (folder, name, instrumental) VALUES ('Bo/Quiet', '01.mp3', 1)")
		run1(t, d, "INSERT INTO api_tokens (name, hash, created) VALUES ('mine', 'x', 0)")
		run1(t, d, "INSERT INTO picked (folder) VALUES ('Bo/Quiet')")
		run1(t, d, "INSERT INTO spelling_apart (kind, names) VALUES ('artist', '[]')")
		run1(t, d, "INSERT INTO pairings (folder, data) VALUES ('preview/x', '{}')")
	})
	var checkedFiles int
	onDatabase(t, func(d *sql.DB) { checkedFiles = count(t, d, "SELECT count(*) FROM checked") })
	if wrong := pagesNow(t); wrong["/bibliothek"] == before["/bibliothek"] {
		t.Fatal("the test spoils nothing the page shows")
	}

	out := kontor(t, "rebuild")
	for _, want := range []string{"2 albums, 2 read, 0 gone", "books: 1 books, 1 read, 0 gone", "kontor-before-rebuild.db"} {
		if !strings.Contains(out, want) {
			t.Errorf("rebuild lacks %q:\n%s", want, out)
		}
	}

	onDatabase(t, func(d *sql.DB) {
		for query, want := range map[string]int{
			"SELECT count(*) FROM albums WHERE title = 'Wrong'":    0,
			"SELECT count(*) FROM books WHERE title = 'Wrong'":     0,
			"SELECT count(*) FROM album_notes WHERE source='mine'": 1,
			"SELECT count(*) FROM watched":                         1,
			"SELECT count(*) FROM revised":                         1,
			"SELECT count(*) FROM checked":                         checkedFiles,
			"SELECT count(*) FROM meta WHERE name = 'password'":    1,
			"SELECT count(*) FROM kept_fields":                     1,
			"SELECT count(*) FROM track_notes":                     1,
			"SELECT count(*) FROM api_tokens":                      1,
			"SELECT count(*) FROM picked":                          1,
			"SELECT count(*) FROM spelling_apart":                  1,
			"SELECT count(*) FROM pairings":                        1,
		} {
			if got := count(t, d, query); got != want {
				t.Errorf("%s: %d, want %d", query, got, want)
			}
		}
		run1(t, d, "DELETE FROM album_notes")
		run1(t, d, "DELETE FROM watched")
		run1(t, d, "DELETE FROM revised")
		run1(t, d, "DELETE FROM checked")
		run1(t, d, "DELETE FROM kept_fields")
		run1(t, d, "DELETE FROM track_notes")
		run1(t, d, "DELETE FROM api_tokens")
		run1(t, d, "DELETE FROM picked")
		run1(t, d, "DELETE FROM spelling_apart")
		run1(t, d, "DELETE FROM pairings")
	})
	for path, page := range pagesNow(t) {
		if page != before[path] {
			t.Errorf("%s differs after the rebuild:\n%s", path, firstDiff(before[path], page))
		}
	}
}

// firstDiff shows the first line two texts differ in.
func firstDiff(a, b string) string {
	old, now := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(old), len(now)) {
		if old[i] != now[i] {
			return "- " + old[i] + "\n+ " + now[i]
		}
	}
	return "other length"
}

// A server at work and a rebuild do not meet, in either order.
func TestRebuildNotBesideServer(t *testing.T) {
	catalogued(t)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()

	release, err := a.lockConfig() // as serve holds it
	if err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"rebuild"}, io.Discard); err != errRuns {
		t.Errorf("rebuild beside the server: %v", err)
	}
	settingsText(t, func(text string) string { return text + "\nlisten: 127.0.0.1:0\n" })
	ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
	defer cancel()
	if err := run(ctx, []string{"serve"}, io.Discard); err != errRuns {
		t.Errorf("serve beside a rebuild: %v", err)
	}
	release()
	kontor(t, "rebuild")
}

// A library that is not mounted keeps its catalogue; the command fails.
func TestRebuildNotMounted(t *testing.T) {
	folders, books := catalogued(t)
	for _, lib := range []string{folders[model.RootLibrary], books[model.RootLibrary]} {
		if err := os.Rename(lib, lib+"-away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(lib, 0o755); err != nil { // the empty mount point
			t.Fatal(err)
		}
	}

	if err := run(context.Background(), []string{"rebuild"}, io.Discard); err == nil {
		t.Error("rebuild of libraries that are not there")
	}
	onDatabase(t, func(d *sql.DB) {
		if albums, novels := count(t, d, "SELECT count(*) FROM albums"), count(t, d, "SELECT count(*) FROM books"); albums != 2 || novels != 1 {
			t.Errorf("catalogue: %d albums, %d books", albums, novels)
		}
	})
}

// Broken off, the catalogue still holds everything, and a second call ends it.
func TestRebuildBrokenOff(t *testing.T) {
	catalogued(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	onDatabase(t, func(d *sql.DB) { run1(t, d, "UPDATE albums SET title = 'Wrong'") })

	if err := run(ctx, []string{"rebuild"}, io.Discard); err == nil {
		t.Error("broken off without a word")
	}
	onDatabase(t, func(d *sql.DB) {
		if n := count(t, d, "SELECT count(*) FROM albums"); n != 2 {
			t.Errorf("%d albums after breaking off", n)
		}
	})
	kontor(t, "rebuild")
	onDatabase(t, func(d *sql.DB) {
		if n := count(t, d, "SELECT count(*) FROM albums WHERE title = 'Wrong'"); n != 0 {
			t.Errorf("%d albums not read anew", n)
		}
	})
}

// A rebuild broken off is run again: the copy stays the one made before the
// first try, until a run ends well.
func TestRebuildKeepsFirstCopy(t *testing.T) {
	_, books := catalogued(t)
	title := func() (got string) {
		t.Helper()
		d, err := sql.Open("sqlite3", filepath.Join(os.Getenv(configEnv), "backups", "kontor-before-rebuild.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		if err := d.QueryRow("SELECT title FROM albums WHERE folder = 'Bo/Quiet'").Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	mark := func(name string) {
		onDatabase(t, func(d *sql.DB) { run1(t, d, "UPDATE albums SET title = '"+name+"' WHERE folder = 'Bo/Quiet'") })
	}
	rebuild := func() error { return run(context.Background(), []string{"rebuild"}, io.Discard) }

	// The books are away, so the run fails after the music was read anew.
	mark("First")
	away := books[model.RootLibrary] + ".away"
	if err := os.Rename(books[model.RootLibrary], away); err != nil {
		t.Fatal(err)
	}
	if err := rebuild(); err == nil {
		t.Fatal("the run did not fail")
	}
	if err := os.Rename(away, books[model.RootLibrary]); err != nil {
		t.Fatal(err)
	}

	// The run again says that it kept the older copy, and from when it is.
	mark("Second")
	kept := time.Date(2026, 3, 4, 5, 6, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(os.Getenv(configEnv), "backups", "kontor-before-rebuild.db"), kept, kept); err != nil {
		t.Fatal(err)
	}
	if out := kontor(t, "rebuild"); !strings.Contains(out, "older copy of 2026-03-04 05:06 kept") {
		t.Errorf("says nothing of the kept copy:\n%s", out)
	}
	if got := title(); got != "First" {
		t.Errorf("after the run again the copy holds %q, want %q", got, "First")
	}

	mark("Third")
	if err := rebuild(); err != nil {
		t.Fatal(err)
	}
	if got := title(); got != "Third" {
		t.Errorf("after a run that ended well the copy holds %q, want %q", got, "Third")
	}
}

package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/i18n"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// held adds a job to queue that keeps those after it waiting until the
// returned function is called, or the test ends.
func held(t *testing.T, queue *jobs.Queue) func() {
	t.Helper()
	free := make(chan struct{})
	release := sync.OnceFunc(func() { close(free) })
	if err := queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-free; return nil }}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

// quiet waits until busy is false; a page is being answered, so it must not end
// the test itself.
func quiet(t *testing.T, busy func() bool) {
	for end := time.Now().Add(pageWait); busy(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Error("it does not end")
			return
		}
	}
}

// The writing of tags that ends while the page of the form is read does not
// leave the old tags there as if nothing were going on.
func TestEditEndsWhileRead(t *testing.T) {
	const write = "/tags-schreiben/Ann%20B/Fog%20%231"
	writer, in, dir := editServer(t)
	watching(t, in)
	until(t, queues[in].Serving)
	_, body := get(t, writer, editPath, "de")
	form := editForm(body)
	form.Set("t.1.TITLE", "Second")
	if code, at := postLocation(t, writer, editPath, form); code != http.StatusSeeOther || at != editPath {
		t.Fatalf("preview: %d to %s", code, at)
	}
	preview := editForm(editShows(t, writer, "In die Dateien schreiben"))

	release := held(t, queues[in])
	if code, _ := postLocation(t, writer, write, preview); code != http.StatusSeeOther {
		t.Fatalf("write: %d", code)
	}

	// A second server reads for the page, on the same queue. The writing ends
	// once it has read the album twice, the second time for the form: the lyric
	// files are the last of that.
	var reads atomic.Int32
	base := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
	folders := files.Folders{}
	for _, root := range []model.Root{model.RootInbox, model.RootLibrary, model.RootTrash} {
		folders[root] = filepath.Join(base, string(root))
	}
	reader := pageReader(t, databases[writer], folders, in, "FROM side_lyrics WHERE folder", func() bool { return reads.Add(1) == 2 }, func() {
		release()
		quiet(t, func() bool { return queues[in].Busy("library.edit", "Ann B/Fog #1") })
	})

	_, page := get(t, reader, editPath, "de")
	if reads.Load() < 2 {
		t.Fatal("the writing never ended")
	}
	if !strings.Contains(page, i18n.T("de", "edit.waiting")) && !strings.Contains(page, `value="Second"`) {
		t.Errorf("neither waiting nor the new tags:\n%s", page)
	}
}

// pageReader is a second server on the database and the queue of in, whose
// pages of the tags run then as testkit.BetweenWhen says.
func pageReader(t *testing.T, d *sql.DB, folders files.Folders, in *inbox.Service, query string, when func() bool, then func()) *httptest.Server {
	t.Helper()
	read := testkit.BetweenWhen(t, d, query, when, then)
	lib := library.New(repos.NewAlbums(read), repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	lib.UseChanges(libraries[in][model.MusicLibrary], queues[in])
	return server
}

// A run over originals that ends while their page is read does not leave them
// there as ready, with the run over.
func TestOriginalsRunEndsWhileRead(t *testing.T) {
	const ready = "Bereit (1)"
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	s := fogSite(t, program)
	post(t, s.server, originalsPage+"/pruefen", nil, "")
	until(t, func() bool { _, body := get(t, s.server, originalsPage, "de"); return strings.Contains(body, ready) })
	_, values := ticked(t, s, originalsPage)

	// A second service and server read for the page, on the same queue and runs.
	// The run ends once all is read: the last is what an undo brought back,
	// asked like what was retired before it.
	var armed atomic.Bool
	var asked atomic.Int32
	var release func()
	care := careOf(t, s.books)
	read := testkit.BetweenWhen(t, s.db, "FROM changes WHERE kind", func() bool { return armed.Load() && asked.Add(1) == 2 }, func() {
		release()
		quiet(t, func() bool { return care.Retiring().Running })
	})
	reader := books.New([]books.Library{{Name: shelfName, Folders: s.folders, Books: repos.NewBooks(s.db, shelfName), Marks: repos.NewMark(s.db).Of(shelfName), Paths: bookRules()}})
	backup := originalsOf(t, reader)
	backup.UseOriginals(repos.NewOriginals(read), s.folders)
	reader.UseInbox(books.Inbox{Waiting: repos.NewWaitingBooks(s.db), Queue: jobs.New(), Fixes: s.fixes, Looks: jobs.New()})
	backup.Resume()
	if _, err := reader.Scan(t.Context(), shelfName, func(look func() error) error { return look() }); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.ScanOriginals(t.Context()); err != nil {
		t.Fatal(err)
	}
	keep(t, bookServices, s.db, reader)
	keep(t, cares, reader, care)
	server, _ := serveInbox(t, s.db, library.New(repos.NewAlbums(s.db), repos.NewMark(s.db), s.music, rules(t)), s.music, nil)
	says(t, server, originalsPage, ready)

	release = held(t, s.fixes)
	if code, at := postLocation(t, server, pickAction, url.Values{"buch": values, "confirm": {"1"}}); code != http.StatusSeeOther || at != originalsPage {
		t.Fatalf("retire: %d to %s %q", code, at, values)
	}
	armed.Store(true)
	_, page := get(t, server, originalsPage, "de")
	if got := care.Retiring(); got.Running || got.Done != 1 {
		t.Fatalf("the run did not end: %+v", got)
	}
	if !strings.Contains(page, "/stand?lauf") && strings.Contains(page, ready) {
		t.Errorf("the run is over, and what it took is ready:\n%s", page)
	}
}

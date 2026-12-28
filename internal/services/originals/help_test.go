package originals

// What these tests share with those of books, which no program code offers.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const (
	novels = "novels"
)

// shelves names books.Service, so that site can embed both services.
type shelves = books.Service

// site is the originals with the books they are matched with.
type site struct {
	*shelves
	*Service
}

// siteOf wires the originals of these libraries, without folder or inbox.
func siteOf(libraries ...books.Library) site {
	held := books.New(libraries)
	return site{held, New(held)}
}

// useInbox hands the books an inbox and has the moves come back, as a start of
// the program does.
func (s site) useInbox(in books.Inbox) {
	s.UseInbox(in)
	s.Resume()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func libraryOn(d *sql.DB, name string, folders files.Folders) books.Library {
	return books.Library{Name: name, Folders: folders, Books: repos.NewBooks(d, name), Marks: repos.NewMark(d).Of(name)}
}

// fresh returns a service with one empty library and its folder.
func fresh(t *testing.T) (site, string) {
	t.Helper()
	folders := testkit.Folders(t)
	return siteOf(libraryOn(testkit.Database(t), novels, folders)), folders[model.RootLibrary]
}

func atOnce(look func() error) error { return look() }

func scanned(t *testing.T, s site, want books.Result) {
	t.Helper()
	got, err := s.Scan(context.Background(), novels, atOnce)
	if err != nil || got != want {
		t.Fatalf("scan: %+v, %v, want %+v", got, err, want)
	}
}

// reading has the library being read until over is called.
func reading(t *testing.T, s site) (over func()) {
	t.Helper()
	began, open, done := make(chan struct{}), make(chan struct{}), make(chan error)
	go func() {
		_, err := s.Scan(context.Background(), novels, func(look func() error) error {
			close(began)
			<-open
			return look()
		})
		done <- err
	}()
	<-began
	return func() {
		close(open)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// failRead has a scan of the library fail, so it is not read in full.
func failRead(t *testing.T, s site, why string) {
	t.Helper()
	failed := errors.New(why)
	_, err := s.Scan(context.Background(), novels, func(func() error) error { return failed })
	if !errors.Is(err, failed) {
		t.Errorf("scan: %v", err)
	}
}

// changed notes a change of the library that no scan has seen.
func changed(t *testing.T, log *repos.Changes) {
	t.Helper()
	if _, err := log.Add(model.Change{Kind: model.ChangeMove, Folder: "Ann Lee/Fog", State: model.StateApplied, Created: time.Now()}); err != nil {
		t.Error(err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fixesOf is the queue the buttons of the originals go to.
func fixesOf(s site) *jobs.Queue {
	fixes, _ := s.Queues()
	return fixes
}

// serving serves a queue until cut is called, which ends the program; over
// returns once that happened and nothing runs any more.
func serving(t *testing.T, queue *jobs.Queue) (cut, over func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	t.Cleanup(func() { cancel(); <-done })
	return cancel, func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("the program does not end")
		}
	}
}

// unbegun asks while the queue is busy, then ends the program before that runs.
func unbegun(t *testing.T, queue *jobs.Queue, ask func() error) {
	t.Helper()
	cut, over := serving(t, queue)
	began := make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
	cut()
	over()
}

// resumed restores a queue and waits until it has done everything.
func resumed(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
	serving(t, queue)
	drained(t, queue)
}

// drained waits until a queue has done what is in it now.
func drained(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	done := make(chan struct{})
	if err := queue.Add(jobs.Job{Kind: "test", Run: func(context.Context) error { close(done); return nil }}); err != nil {
		t.Fatal(err)
	}
	<-done
	for queue.Busy("test", "") {
		time.Sleep(time.Millisecond)
	}
}

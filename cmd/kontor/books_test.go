package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// oneOfEach puts an album into the music and a book into the audiobooks.
func oneOfEach(t *testing.T) (music, books files.Folders) {
	t.Helper()
	music = testkit.Folders(t)
	config(t, music, false)
	books = addBooks(t, music)
	testkit.Audio(t, filepath.Join(music[model.RootLibrary], "Ann/One/1.flac"), model.Tags{"ALBUM": {"One"}})
	testkit.Audio(t, filepath.Join(books[model.RootLibrary], "Bo/Fog/Fog.m4b"), model.Tags{"ALBUM": {"Fog"}})
	return music, books
}

// kontor scan reads the music and the audiobooks; a library that is not there
// is told and keeps the others from nothing.
func TestScanAll(t *testing.T) {
	music, books := oneOfEach(t)
	// A file that is there for a moment only also changes the time.
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(books[model.RootLibrary], old, old); err != nil {
		t.Fatal(err)
	}
	if got := kontor(t, "scan"); got != "1 albums, 1 read, 0 gone\nbooks: 1 books, 1 read, 0 gone\n" {
		t.Errorf("first scan: %q", got)
	}
	if got := kontor(t, "scan"); got != "1 albums, 0 read, 0 gone\nbooks: 1 books, 0 read, 0 gone\n" {
		t.Errorf("second scan: %q", got)
	}

	if info, err := os.Stat(books[model.RootLibrary]); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("a scan wrote into the audiobooks: %v, %v", info.ModTime(), err)
	}

	for name, c := range map[string]struct{ folder, line, err string }{
		"no audiobooks": {books[model.RootLibrary], "1 albums, 0 read, 0 gone\n", `library "books"`},
		"no music":      {music[model.RootLibrary], "books: 1 books, 0 read, 0 gone\n", "library"},
	} {
		if err := os.Rename(c.folder, c.folder+"-away"); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := run(context.Background(), []string{"scan"}, &out); err == nil || !strings.Contains(err.Error(), c.err) || !strings.Contains(out.String(), c.line) {
			t.Errorf("%s: %v\n%s", name, err, out.String())
		}
		if err := os.Rename(c.folder+"-away", c.folder); err != nil {
			t.Fatal(err)
		}
	}
	if got := kontor(t, "scan"); !strings.HasSuffix(got, "books: 1 books, 0 read, 0 gone\n") {
		t.Errorf("the books did not stay: %q", got)
	}
}

// The server reads the audiobooks after the music at its start, also when the
// music is not there.
func TestServeScansBooks(t *testing.T) {
	music, _ := oneOfEach(t)
	if err := os.RemoveAll(music[model.RootLibrary]); err != nil {
		t.Fatal(err)
	}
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
	waitFor(t, "the audiobooks at the start", func() bool {
		cards, err := a.books.Cards(booksName)
		p, _ := a.books.Progress(booksName)
		return err == nil && len(cards) == 1 && !p.Running
	})
	cancel()
	<-stopped
	a.running.Wait() // the read of the books, which still writes
}

// lockTaker takes the lock of the changes while a book is read.
type lockTaker struct {
	a     *app
	taken chan struct{}
}

func (l lockTaker) Chapters(context.Context, string) ([]model.Chapter, error) {
	go l.a.changes.Alone(func() error { close(l.taken); return nil })
	select {
	case <-l.taken:
	case <-time.After(waitLimit):
	}
	return nil, nil
}

// While the books are read, which can take an hour, the music is scanned and
// changed.
func TestBooksHoldUpNothing(t *testing.T) {
	oneOfEach(t)
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	taken := make(chan struct{})
	a.books.UseChapters(lockTaker{a, taken})
	if _, err := a.scanBooks(context.Background(), booksName); err != nil {
		t.Fatal(err)
	}
	select {
	case <-taken:
	default:
		t.Error("reading the books holds the lock")
	}
}

// The lock lies in the trash of the music. With that disk away no change can
// run, and the audiobooks are read without it; nothing is made in its place.
func TestScanBooksWithoutMusicDisk(t *testing.T) {
	music, _ := oneOfEach(t)
	disk := filepath.Join(t.TempDir(), "disk")
	settingsText(t, func(text string) string {
		return strings.Replace(text, "trash: "+music[model.RootTrash]+"\n", "trash: "+disk+"/trash\n", 1)
	})
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()

	for _, state := range []string{"no mount point", "empty mount point"} {
		if result, err := a.scanBooks(context.Background(), booksName); err != nil || result.Books != 1 {
			t.Errorf("%s: %+v, %v", state, result, err)
		}
		if exists(disk + "/trash") {
			t.Errorf("%s: a trash was made", state)
		}
		if err := os.MkdirAll(disk, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// A folder of mp3 in auto/books becomes an m4b on the shelf of that library;
// the music never touches it, and its inbox folder stays for the next one.
func TestBookFromInbox(t *testing.T) {
	if _, err := exec.LookPath(ffmpeg.Program); err != nil {
		t.Skip(err)
	}
	folders := testkit.Folders(t)
	config(t, folders, false)
	books := addBooks(t, folders)
	kontor(t, "adopt", booksName)
	// An empty library would pass for one that is not mounted.
	testkit.Audio(t, filepath.Join(books[model.RootLibrary], "Cy/Old/Old.m4b"), nil)
	const folder = "auto/books/Fog"
	for _, name := range []string{"1.mp3", "2.mp3"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], folder, name), model.Tags{"TITLE": {"Part " + name[:1]}, "ALBUM": {"Fog"}})
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"preview", folder, "2d2a1b7f-0000-4000-8000-000000000000"}, &out); err == nil || !strings.Contains(err.Error(), "for audiobooks") {
		t.Errorf("a preview as music: %v", err)
	}

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { a.workBooks(ctx); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	go a.rescan(ctx)

	later := time.Now().Add(time.Hour)
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	wantUnlisted(t, a)
	waitFor(t, "the queue", a.joins.Serving)
	if err := a.books.Pass(ctx, later); err != nil {
		t.Fatal(err)
	}
	id := previewed(t, a, folder)
	if err := a.books.AskStore(folder, id); err != nil {
		t.Fatal(err)
	}
	onShelf := func(n int) func() bool {
		return func() bool {
			cards, err := a.books.Cards(booksName)
			return err == nil && len(cards) == n
		}
	}
	waitFor(t, "the book on the shelf", onShelf(2))
	if !exists(filepath.Join(folders[model.RootInbox], "auto/books")) || exists(filepath.Join(folders[model.RootInbox], folder)) {
		t.Error("of the inbox only the book should go")
	}

	// Taken back, it leaves the shelf and waits again.
	if _, err := a.libraries[booksName].Undo(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the shelf without it", onShelf(1))
	if exists(filepath.Join(books[model.RootLibrary], "Ann Lee")) || !exists(filepath.Join(folders[model.RootInbox], folder, "2.mp3")) {
		t.Error("the undo did not bring the originals back")
	}
}

// previewed asks for the preview of a book and returns its number.
func previewed(t *testing.T, a *app, folder string) (id int64) {
	t.Helper()
	if err := a.books.AskPreview(folder, books.Edits{books.FieldTitle: "Fog", books.FieldAuthors: "Ann Lee"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the preview", func() bool {
		found, err := a.books.Arrival(folder)
		if err != nil || found.Failed != nil {
			t.Fatalf("%v, %v", err, found.Failed)
		}
		if found.Change != nil {
			id = found.Change.ID
		}
		return id != 0
	})
	return id
}

func wantUnlisted(t *testing.T, a *app) {
	t.Helper()
	if found, err := a.inbox.Results(); err != nil || len(found) != 0 {
		t.Errorf("the music lists %v, %v", found, err)
	}
}

// The command line shows nobody what the files name: files of two books are
// not taken in there.
func TestApplyMixed(t *testing.T) {
	if _, err := exec.LookPath(ffmpeg.Program); err != nil {
		t.Skip(err)
	}
	folders := testkit.Folders(t)
	config(t, folders, false)
	library := addBooks(t, folders)[model.RootLibrary]
	kontor(t, "adopt", booksName)
	testkit.Audio(t, filepath.Join(library, "Cy/Old/Old.m4b"), nil)
	const folder = "auto/books/Weather"
	for name, album := range map[string]string{"1.mp3": "Fog", "2.mp3": "Sea"} {
		testkit.Audio(t, filepath.Join(folders[model.RootInbox], folder, name), model.Tags{"ALBUM": {album}})
	}

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { a.workBooks(ctx); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	waitFor(t, "the queue", a.joins.Serving)
	if err := a.books.Pass(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	apply := func(id int64, want error) {
		t.Helper()
		err := run(ctx, []string{"apply", strconv.FormatInt(id, 10)}, &bytes.Buffer{})
		if !errors.Is(err, want) || exists(filepath.Join(library, "Ann Lee")) {
			t.Errorf("apply %d: %v, want %v", id, err, want)
		}
	}
	first := previewed(t, a, folder)
	apply(first, books.ErrMixed)

	// Older previews are still planned, and nobody asks for them any more.
	if err := a.books.Save(folder, books.Edits{books.FieldYear: "2020"}); err != nil {
		t.Fatal(err)
	}
	apply(first, books.ErrNoPlan)
	second := previewed(t, a, folder)
	apply(first, books.ErrNoPlan)

	// What could not be read for a moment is not known to be one book.
	link := filepath.Join(folders[model.RootInbox], folder, "x.mp3")
	if err := os.Symlink("nowhere", link); err != nil {
		t.Fatal(err)
	}
	if err := a.books.Pass(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	apply(second, books.ErrProblem)
}

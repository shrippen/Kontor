package main

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

const (
	booksName = "books"
	bookPaths = "paths: { rules: [{ path: $author/$title/$title }] }"
)

// addBooks adds a library to the settings of a test and returns its
// folders; those of the books are there and empty.
func addBooks(t *testing.T, folders files.Folders) files.Folders {
	t.Helper()
	base := filepath.Dir(folders[model.RootInbox])
	books := files.Folders{model.RootInbox: folders[model.RootInbox], model.RootLibrary: filepath.Join(base, "books"), model.RootTrash: filepath.Join(base, "trash-books")}
	for _, root := range []model.Root{model.RootLibrary, model.RootTrash} {
		if err := os.Mkdir(books[root], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	text := "\nlibraries:\n  - { name: " + booksName + ", kind: audiobook, library: " + books[model.RootLibrary] + ", trash: " + books[model.RootTrash] + ", " + bookPaths + " }\n"
	settingsText(t, func(old string) string { return old + text })
	return books
}

// settingsText changes the settings file of a test.
func settingsText(t *testing.T, change func(string) string) {
	t.Helper()
	name := filepath.Join(os.Getenv(configEnv), "kontor.yaml")
	old, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(change(string(old))), 0o600); err != nil {
		t.Fatal(err)
	}
}

// plannedBook stores the import of a file of the inbox into the books, in
// the folder the music uses for the test album. No service plans books yet.
func plannedBook(t *testing.T, state model.ChangeState) string {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	from := model.Place{Root: model.RootInbox, Rel: "auto/Audiobooks/book.m4b"}
	path := filepath.Join(a.set.Inbox, from.Rel)
	testkit.Audio(t, path, model.Tags{model.TagAlbum: {"Book"}})
	sum := model.ContentSum(string(readFile(t, path)))
	const folder = "Old Artist/[1999] old album"
	c := model.Change{Kind: model.ChangeImport, Title: "book", Folder: folder, State: state, Steps: []model.Step{
		{Kind: model.StepCopy, From: from, To: model.Place{Root: model.RootLibrary, Rel: folder + "/book.m4b"}, FromSum: sum},
		{Kind: model.StepMove, From: from, To: model.Place{Root: model.RootTrash, Rel: "t/book.m4b"}, FromSum: sum},
	}}
	if _, err := a.libraries[booksName].Preview(c, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(folder, "book.m4b")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// The commands carry out a change in its own library; Navidrome hears of the
// music only. Out of kontor.yaml, a library's changes are only shown.
func TestCommandsOfLibraries(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	got := withNavidrome(t, folders, false, nil)
	books := addBooks(t, folders)

	if err := run(context.Background(), []string{"adopt", "bokos"}, io.Discard); err == nil || !strings.Contains(err.Error(), "bokos") {
		t.Errorf("adopt an unknown library: %v", err)
	}
	book := plannedBook(t, model.StatePlanned)
	err := run(context.Background(), []string{"apply", "1"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), `kontor adopt "books"`) {
		t.Errorf("apply in an empty library: %v", err)
	}
	kontor(t, "adopt", booksName)

	kontor(t, "apply", "1")
	if !exists(filepath.Join(books[model.RootLibrary], book)) || exists(filepath.Join(folders[model.RootLibrary], book)) {
		t.Error("the book is not in its library")
	}
	got.want(t, "book")
	kontor(t, "preview", "new album")
	kontor(t, "apply", "2")
	got.want(t, "album", []string{albumTarget})

	kontor(t, "undo", "1")
	if exists(filepath.Join(books[model.RootLibrary], book)) || !exists(filepath.Join(folders[model.RootInbox], "auto/Audiobooks/book.m4b")) {
		t.Error("the book is not back")
	}
	if !exists(filepath.Join(folders[model.RootLibrary], "Old Artist/[1999] old album/01.01 - old title 1.mp3")) {
		t.Error("the album went with the book")
	}
	got.want(t, "undo of the book")
	list := kontor(t, "changes")
	if strings.Count(list, "\tlibrary books\n") != 2 {
		t.Errorf("history:\n%s", list)
	}

	settingsText(t, func(text string) string { before, _, _ := strings.Cut(text, "\nlibraries:"); return before })
	if out := kontor(t, "show", "3"); !strings.Contains(out, "library books") {
		t.Errorf("show:\n%s", out)
	}
	for _, command := range []string{"apply", "undo", "retry"} {
		err := run(context.Background(), []string{command, "3"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), `its library is not in kontor.yaml: "books"`) {
			t.Errorf("%s: %v", command, err)
		}
	}
	kontor(t, "undo", "2")
	got.want(t, "undo of the album", []string{albumTarget})
}

// The server repairs each library at its start. One whose folder is gone is
// told in the log and leaves the music alone.
func TestServeRepairsLibraries(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".mp3", 2)
	config(t, folders, false)
	settingsText(t, func(text string) string { return text + "\nlisten: 127.0.0.1:0\n" })
	books := addBooks(t, folders)
	kontor(t, "adopt", booksName)
	book := plannedBook(t, model.StateRunning) // died before the first step
	kontor(t, "preview", "new album")

	log := logs(t)
	// serve runs the server until something has happened.
	serve := func(happened func() bool) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- run(ctx, []string{"serve"}, &bytes.Buffer{}) }()
		for deadline := time.Now().Add(30 * time.Second); !happened(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("timed out:\n%s", log)
				break
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}

	away := books[model.RootLibrary] + "-away"
	if err := os.Rename(books[model.RootLibrary], away); err != nil {
		t.Fatal(err)
	}
	serve(func() bool { return strings.Contains(log.String(), "music folder is not there") })
	kontor(t, "apply", "2")
	kontor(t, "undo", "2")

	if err := os.Rename(away, books[model.RootLibrary]); err != nil {
		t.Fatal(err)
	}
	serve(func() bool { return exists(filepath.Join(books[model.RootTrash], "t/book.m4b")) }) // the last step
	if !exists(filepath.Join(books[model.RootLibrary], book)) {
		t.Error("the book did not come in")
	}
}

// A link to the folder of a library in kontor.yaml is not adopted as another
// one: two services would work on the same files.
func TestAdoptRefusesOtherLibrary(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	books := addBooks(t, folders)
	kontor(t, "adopt", booksName)

	link, trash := filepath.Join(t.TempDir(), "link"), t.TempDir()
	settingsText(t, func(text string) string {
		return text + "  - { name: new, kind: audiobook, library: " + link + ", trash: " + trash + ", " + bookPaths + " }\n"
	})
	for owner, folder := range map[string]string{"the music": folders[model.RootLibrary], `"books"`: books[model.RootLibrary]} {
		if err := os.Symlink(folder, link); err != nil {
			t.Fatal(err)
		}
		err := run(context.Background(), []string{"adopt", "new"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), owner) {
			t.Errorf("adopt the folder of %s: %v", owner, err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}

	// Its own mark is no obstacle.
	kontor(t, "adopt", booksName)
	kontor(t, "adopt")
}

// A library with a new name in kontor.yaml is refused with the command that
// takes it over, and works after it.
func TestAdoptRenamed(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	addBooks(t, folders)
	kontor(t, "adopt", booksName)
	settingsText(t, func(text string) string { return strings.Replace(text, "name: "+booksName, "name: novels", 1) })

	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if err := a.libraries["novels"].Writable(); err == nil || !strings.Contains(err.Error(), `kontor adopt "novels"`) {
		t.Errorf("before adopt: %v", err)
	}
	kontor(t, "adopt", "novels")
	if err := a.libraries["novels"].Writable(); err != nil {
		t.Errorf("after adopt: %v", err)
	}
}

// A library without rules, or with one that names no field of a book, is told
// at the start.
func TestLibraryNeedsPaths(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	addBooks(t, folders)
	for paths, want := range map[string]string{"": "kontor.example.yaml", ", paths: { rules: [{ path: $album/$title }] }": "$album"} {
		settingsText(t, func(text string) string {
			before, _, _ := strings.Cut(text, "\nlibraries:")
			return before + "\nlibraries:\n  - { name: novels, kind: audiobook, library: /novels, trash: /novels-trash" + paths + " }\n"
		})
		err := run(context.Background(), []string{"changes"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), `library "novels"`) {
			t.Errorf("%q: %v", paths, err)
		}
	}
}

// audiobookshelf takes a tag for the same whichever program named it: one that
// tone wrote goes when a book has or drops that tag. The original comes back
// as it was.
func TestBookForeignTags(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	books := addBooks(t, folders)
	kontor(t, "adopt", booksName)
	original := filepath.Join(folders[model.RootInbox], "auto/Fog/1.m4b")
	testkit.Audio(t, original, model.Tags{"PART": {"9"}, "SERIES": {"Old"}, "ASIN": {"B00"}, "MOOD": {"mine"}})
	for _, tag := range []string{"PART", "SERIES", "ASIN", "MOOD"} {
		testkit.Foreign(t, original, tag)
	}
	before := testkit.Tree(t, folders[model.RootInbox])

	sum := model.ContentSum(string(readFile(t, original)))
	planned, err := plan.Book(model.Book{Title: "Fog", ASIN: "B01", Series: []model.BookSeries{{Name: "New"}}}, plan.BookFiles{
		Track: model.Track{Place: model.Place{Root: model.RootInbox, Rel: "auto/Fog/1.m4b"}}, Sum: sum,
		Path: "Ann/Fog/Fog.m4b", Folder: "auto/Fog", Held: []plan.Held{{Name: "1.m4b", Sum: sum}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.libraries[booksName].Preview(planned, model.OriginOwner)
	a.db.Close()
	if err != nil {
		t.Fatal(err)
	}

	kontor(t, "apply", "1")
	data := readFile(t, filepath.Join(books[model.RootLibrary], "Ann/Fog/Fog.m4b"))
	if left := bytes.Count(data, []byte(testkit.ToneSpace)); left != 1 || !bytes.Contains(data, []byte("MOOD")) {
		t.Errorf("%d tags of tone, want only MOOD", left)
	}
	kontor(t, "undo", "1")
	if after := testkit.Tree(t, folders[model.RootInbox]); !maps.Equal(after, before) {
		t.Errorf("the original is not back: %v, want %v", after, before)
	}
}

// An m4b joined in the work folder beside kontor.yaml comes in and goes back;
// nobody makes that folder for it.
func TestBookFromWork(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, false)
	books := addBooks(t, folders)
	kontor(t, "adopt", booksName)
	work := filepath.Join(os.Getenv(configEnv), workDir)
	if exists(work) {
		t.Error("a work folder without a book")
	}

	joined, original := filepath.Join(work, "7/book.m4b"), filepath.Join(folders[model.RootInbox], "auto/Fog/1.mp3")
	testkit.Audio(t, joined, model.Tags{"TITLE": {"x"}})
	testkit.Audio(t, original, model.Tags{"TITLE": {"x"}})
	planned, err := plan.Book(model.Book{Title: "Fog"}, plan.BookFiles{
		Track: model.Track{Place: model.Place{Root: model.RootWork, Rel: "7/book.m4b"}}, Sum: model.ContentSum(string(readFile(t, joined))),
		Path: "Ann/Fog/Fog.m4b", Folder: "auto/Fog", Held: []plan.Held{{Name: "1.mp3", Sum: model.ContentSum(string(readFile(t, original)))}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.libraries[booksName].Preview(planned, model.OriginOwner)
	a.db.Close()
	if err != nil {
		t.Fatal(err)
	}

	kontor(t, "apply", "1")
	book := filepath.Join(books[model.RootLibrary], "Ann/Fog/Fog.m4b")
	if !exists(book) || exists(original) || !exists(joined) {
		t.Error("the book did not come in")
	}
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	kontor(t, "undo", "1")
	if exists(book) || !exists(original) {
		t.Error("the book is not back")
	}
}

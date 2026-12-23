package change_test

import (
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const booksName = "books"

// soon is long enough for a lock nobody holds.
const soon = 300 * time.Millisecond

// withBooks adds a library with folders of its own to that of w: the same
// database, the same inbox.
func (w world) withBooks(t *testing.T) world {
	t.Helper()
	base := t.TempDir()
	books := world{db: w.db, of: booksName, imports: w.imports, folders: files.Folders{
		model.RootInbox: w.folders[model.RootInbox], model.RootLibrary: filepath.Join(base, "books"), model.RootTrash: filepath.Join(base, "trash")}}
	if err := os.Mkdir(books.folders[model.RootLibrary], 0o755); err != nil {
		t.Fatal(err)
	}
	if err := books.good().Adopt(); err != nil {
		t.Fatal(err)
	}
	return books
}

// crashed stores an import and lets it die before step at.
func (w world) crashed(t *testing.T, from, to string, at int) model.Change {
	t.Helper()
	planned := w.plannedAs(t, ".flac", from, to)
	crash(t, func() { _ = w.service(w.failing(at, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
	return planned
}

// Two libraries with an album in a folder of the same name: repairing and
// taking back one leaves the other alone.
func TestLibrariesApart(t *testing.T) {
	const folder = "Artist/[2018] Album"
	music := newWorld(t)
	books := music.withBooks(t)
	for at := range 2 * tracks {
		emptyMusic, emptyBooks := music.library(t), books.library(t)
		album, book := music.crashed(t, "new", folder, at), books.crashed(t, "book", folder, at)
		half := music.library(t)

		if err := books.good().Repair(); err != nil {
			t.Fatalf("step %d: %v", at, err)
		}
		if got := music.library(t); !maps.Equal(got, half) {
			t.Errorf("step %d: repairing the books changed the music: %v", at, got)
		}
		if a, b := music.state(t, album.ID), music.state(t, book.ID); a != model.StateRunning || b != model.StateApplied {
			t.Errorf("step %d: album %s, book %s", at, a, b)
		}
		if err := music.good().Repair(); err != nil {
			t.Fatalf("step %d: %v", at, err)
		}
		if a := music.state(t, album.ID); a != model.StateApplied {
			t.Errorf("step %d: album %s", at, a)
		}

		// Taken back by the wrong service, it would find the files of the
		// other album.
		full := books.library(t)
		if _, err := music.good().Undo(book.ID); err == nil {
			t.Errorf("step %d: the music took a book back", at)
		}
		if _, err := music.good().Undo(album.ID); err != nil {
			t.Errorf("step %d: %v", at, err)
		}
		if got := books.library(t); !maps.Equal(got, full) {
			t.Errorf("step %d: undo in the music changed the books: %v", at, got)
		}
		if _, err := books.good().Undo(book.ID); err != nil {
			t.Errorf("step %d: %v", at, err)
		}
		if !maps.Equal(music.library(t), emptyMusic) || !maps.Equal(books.library(t), emptyBooks) {
			t.Errorf("step %d: libraries differ after undo", at)
		}
	}
}

// Each change goes to the service of its library; one kontor.yaml no longer
// names has none.
func TestLibraryOfChange(t *testing.T) {
	music := newWorld(t)
	books := music.withBooks(t)
	planned := books.planned(t, ".flac")
	if planned.Library != booksName {
		t.Errorf("planned for %q", planned.Library)
	}

	all := change.Libraries{model.MusicLibrary: music.good(), booksName: books.good()}
	service, err := all.Of(planned)
	if err != nil {
		t.Fatal(err)
	}
	if err := music.good().Apply(planned.ID); err == nil || len(music.library(t)) != 1 {
		t.Errorf("the music applied a change of the books: %v", err)
	}
	if err := music.good().Retry(planned.ID); err == nil || errors.Is(err, change.ErrState) {
		t.Errorf("the music would retry a change of the books: %v", err)
	}
	if err := service.Apply(planned.ID); err != nil {
		t.Error(err)
	}

	delete(all, booksName)
	if _, err := all.Of(planned); !errors.Is(err, change.ErrNoLibrary) {
		t.Errorf("got %v", err)
	}
}

// The catalogue is that of the music: a book is no album of it.
func TestBooksNotInCatalogue(t *testing.T) {
	music := newWorld(t)
	books := music.withBooks(t)
	planned := books.planned(t, ".flac")
	var told []string
	service := books.good()
	service.OnApplied(func(folders []string) { told = append(told, folders...) })
	if err := service.Apply(planned.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := repos.NewAlbums(music.db).Folders(); err != nil || len(got) != 0 {
		t.Errorf("catalogue %v %v", got, err)
	}
	if got := music.added(t); len(got) != 0 {
		t.Errorf("notes %v", got)
	}
	if len(told) != 1 || told[0] != planned.Folder {
		t.Errorf("told of %v", told)
	}
}

// While a crashed change of the books holds an inbox folder, the music
// neither imports nor moves it, nor puts a new one in its place.
func TestInboxHeldByOther(t *testing.T) {
	music := newWorld(t)
	books := music.withBooks(t)
	trash := model.Place{Root: model.RootTrash, Rel: "shelved"}
	album := music.plannedAs(t, ".flac", "auto/new", "Artist/Album")
	shelve := music.plannedShelveOf(t, "auto/new", trash)
	books.crashed(t, "auto/new", "Author/Book", 1) // the same files

	inbox := testkit.Tree(t, music.folders[model.RootInbox])
	for name, id := range map[string]int64{"import": album.ID, "shelve": shelve.ID} {
		if err := music.good().Apply(id); !errors.Is(err, change.ErrUnfinished) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := testkit.Tree(t, music.folders[model.RootInbox]); !maps.Equal(got, inbox) {
		t.Errorf("inbox differs: %v", got)
	}

	if err := books.good().Repair(); err != nil {
		t.Fatal(err)
	}
	// Taken back, the import holds the name also for the others.
	if err := os.RemoveAll(filepath.Join(music.folders[model.RootInbox], "auto/new")); err != nil {
		t.Fatal(err)
	}
	applied, err := music.good().List(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := books.good().Undo(applied[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(music.folders[model.RootInbox], "auto/new")); err != nil {
		t.Fatal(err)
	}
	err = music.good().Receive(model.Place{Root: model.RootInbox, Rel: "auto/new"}, func(change.Put) error { return io.ErrUnexpectedEOF })
	if !errors.Is(err, change.ErrUsed) {
		t.Errorf("receive: %v", err)
	}
}

// A preview from before the books took the same files is not carried out
// when they come again.
func TestImportedByOther(t *testing.T) {
	music := newWorld(t)
	books := music.withBooks(t)
	album := music.plannedAs(t, ".flac", "new", "Artist/Album")
	book := books.plannedAs(t, ".flac", "new", "Author/Book")
	if err := books.good().Apply(book.ID); err != nil {
		t.Fatal(err)
	}
	testkit.Album(t, music.folders, "new", ".flac", tracks)
	if err := music.good().Apply(album.ID); !errors.Is(err, change.ErrImported) {
		t.Errorf("got %v", err)
	}
}

// Writers that share an inbox share the lock; folders that are not there
// are told before it, so they hold up nobody.
func TestOneLock(t *testing.T) {
	music := newWorld(t)
	books := music.withBooks(t)
	writer := apply.New(books.folders, apply.Writable)
	writer.LockIn(music.folders[model.RootTrash])
	planned := books.planned(t, ".flac")

	done := make(chan error, 1)
	err := music.good().Alone(func() error {
		go func() { done <- books.service(writer).Apply(planned.ID) }()
		select {
		case err := <-done:
			return errors.Join(errors.New("a book came in while the music had the lock"), err)
		case <-time.After(soon):
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	unlock, err := writer.Lock()
	if err != nil {
		t.Fatal(err)
	}
	free := make(chan error, 1)
	go func() { free <- music.good().Writable() }()
	select {
	case err := <-free:
		t.Errorf("the music wrote while the books had the lock: %v", err)
	case <-time.After(soon):
	}
	unlock()
	if err := <-free; err != nil {
		t.Error(err)
	}

	if err := os.RemoveAll(books.folders[model.RootLibrary]); err != nil {
		t.Fatal(err)
	}
	err = music.good().Alone(func() error {
		_, err := writer.Lock() // would wait for ever
		return err
	})
	if !errors.Is(err, apply.ErrFolder) {
		t.Errorf("without its folder: %v", err)
	}
}

// Books whose folder is gone keep their unfinished change; the music goes on.
func TestBooksFolderGone(t *testing.T) {
	music := newWorld(t)
	books := music.withBooks(t)
	book := books.crashed(t, "book", "Author/Book", 1)
	folder := books.folders[model.RootLibrary]
	if err := os.Rename(folder, folder+"-away"); err != nil {
		t.Fatal(err)
	}

	if err := books.good().Repair(); !errors.Is(err, apply.ErrFolder) {
		t.Errorf("repair: %v", err)
	}
	// An empty mount point is not taken for the library either.
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := books.good().Repair(); !errors.Is(err, change.ErrLibrary) {
		t.Errorf("repair in an empty folder: %v", err)
	}
	album := music.planned(t, ".flac")
	if err := music.good().Apply(album.ID); err != nil {
		t.Errorf("music: %v", err)
	}

	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder+"-away", folder); err != nil {
		t.Fatal(err)
	}
	if err := books.good().Repair(); err != nil {
		t.Error(err)
	}
	if got := books.state(t, book.ID); got != model.StateApplied {
		t.Errorf("book %s", got)
	}
}

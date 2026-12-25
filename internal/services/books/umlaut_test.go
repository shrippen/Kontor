package books

import (
	"io/fs"
	"maps"
	"os"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// "Hörbücher" as the settings name it, each umlaut one sign, and as macOS writes
// it, two signs each.
const (
	typedShelf = "auto/H\u00f6rb\u00fccher"
	macShelf   = "auto/Ho\u0308rbu\u0308cher"
)

// newUmlautIntake is newIntake whose first library is "Hörbücher".
func newUmlautIntake(t *testing.T) intake {
	t.Helper()
	w := newIntake(t)
	w.shelves[novels].Inbox = typedShelf
	writer := apply.New(w.folders[novels], apply.Writable)
	writer.KeepLanes([]string{typedShelf})
	w.use(novels, writer)
	w.shelves[novels].Changes = w.changes[novels]
	w.changes[novels].Guard(w.mayStore)
	return w
}

// A book in the folder as macOS writes it is taken in, keeps the names of the
// disk, and comes back.
func TestTakeInUmlautFolder(t *testing.T) {
	w := newUmlautIntake(t)
	const folder = macShelf + "/Fog"
	w.fogIn(t, folder)
	w.pass(t)
	inbox := w.tree(t, novels, model.RootInbox)

	fog := w.planned(t, folder, fogBook)
	w.stored(t, w.arrival(t, folder))
	w.trashed(t, inbox)
	if _, err := os.Stat(w.path(macShelf)); err != nil {
		t.Errorf("the folder of the library is gone: %v", err)
	}

	// The book alone is gone, so it moved: the inbox is there.
	book := model.WaitingBook{Library: novels, BookEntry: model.BookEntry{Folder: folder}}
	if err := w.unseen(book, fs.ErrNotExist); err != errMoving {
		t.Errorf("a book that went: %v", err)
	}

	if _, err := w.changes[novels].Undo(fog.Change.ID); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) || len(w.tree(t, novels, model.RootLibrary)) != 0 {
		t.Error("the undo left something behind")
	}
	w.pass(t)
	w.arrival(t, folder)
}

// A folder of a library that cannot be read is told of, however it is written.
func TestUmlautFolderUnread(t *testing.T) {
	w := newUmlautIntake(t)
	if err := os.MkdirAll(w.path("auto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", w.path(macShelf)); err != nil {
		t.Fatal(err)
	}
	w.pass(t)
	if why := w.shelves[novels].unseen.Load(); why == nil {
		t.Error("nothing is told")
	}
}

// Audio files in the folder of the library itself are no book, however it is
// written.
func TestUmlautFolderLoose(t *testing.T) {
	w := newUmlautIntake(t)
	testkit.Audio(t, w.path(macShelf+"/1.mp3"), nil)
	w.pass(t)
	if found := w.arrival(t, macShelf); found.Problem != model.BookLoose {
		t.Errorf("problem %q", found.Problem)
	}
}

// Letters whose case the music takes as one, the audiobooks do too.
func TestLibraryOfOtherLetters(t *testing.T) {
	w := newIntake(t)
	for inbox, folder := range map[string]string{"auto/t\u0308x": "auto/T\u0308x", "auto/\u0130x": "auto/ix"} {
		w.shelves[novels].Inbox = inbox
		if w.libraryOf(folder) == nil {
			t.Errorf("%+q is not taken for %+q", folder, inbox)
		}
	}
}

// Names that are not in UTF-8 are the same only byte by byte.
func TestOddNamesStayApart(t *testing.T) {
	w := newIntake(t)
	w.shelves[novels].Inbox = "auto/\xff"
	if w.libraryOf("auto/\xfe") != nil {
		t.Error("taken for the folder of the library")
	}
	if w.libraryOf("AUTO/\xff") == nil {
		t.Error("its own folder is not found")
	}
}

// Both ways of writing side by side: each folder holds its own books, and taking
// in one touches nothing of the other.
func TestBothUmlautFolders(t *testing.T) {
	w := newUmlautIntake(t)
	w.fogIn(t, typedShelf+"/Fog")
	w.fogIn(t, macShelf+"/Fog")
	w.pass(t)
	inbox := w.tree(t, novels, model.RootInbox)

	w.arrival(t, typedShelf+"/Fog")
	w.planned(t, macShelf+"/Fog", fogBook)
	w.stored(t, w.arrival(t, macShelf+"/Fog"))

	left := w.tree(t, novels, model.RootInbox)
	maps.DeleteFunc(inbox, func(name, _ string) bool { return strings.HasPrefix(name, macShelf+"/") })
	if !maps.Equal(left, inbox) {
		t.Errorf("left %q", names(left))
	}
	w.arrival(t, typedShelf+"/Fog")
}

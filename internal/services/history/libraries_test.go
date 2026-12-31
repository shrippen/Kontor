package history_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/history"
	"kontor/internal/testkit"
)

// The history shows the changes of every library, and each is taken back by
// its own; without one in kontor.yaml it is only shown.
func TestOtherLibrary(t *testing.T) {
	music := newWorld(t)
	base := t.TempDir()
	books := music
	books.folders = files.Folders{model.RootInbox: music.folders[model.RootInbox], model.RootLibrary: filepath.Join(base, "books"), model.RootTrash: filepath.Join(base, "trash")}
	if err := os.Mkdir(books.folders[model.RootLibrary], 0o755); err != nil {
		t.Fatal(err)
	}
	books.changes = change.New(music.log.Of("books"), repos.NewMark(music.db).Of("books"), apply.New(books.folders, apply.Writable), books.folders)
	if err := (change.Libraries{"books": books.changes}).Adopt("books"); err != nil {
		t.Fatal(err)
	}

	book, album := books.imported(t), music.imported(t) // both "Artist/Album"
	full := music.library(t)
	music = music.serving(t)
	music.refused(t, book.ID, "library", 0)
	if err := music.history.AskUndo(book.ID); !errors.Is(err, history.ErrNotNow) {
		t.Errorf("undo without its library: %v", err)
	}
	if got, err := music.history.Of("Artist/Album"); err != nil || len(got) != 1 || got[0].ID != album.ID {
		t.Errorf("changes of the album: %+v %v", got, err)
	}
	if got, _, err := music.history.Page(model.ChangeFilter{}, 1); err != nil || len(got) != 2 {
		t.Errorf("history: %d %v", len(got), err)
	}

	// The later album is no later change of the book.
	music.history = history.New(change.Libraries{model.MusicLibrary: music.changes, "books": books.changes}, music.log, music.queue)
	for _, id := range []int64{album.ID, book.ID} {
		if got := music.entry(t, id); got.Action != history.ActionUndo {
			t.Errorf("change %d: %+v", id, got)
		}
	}
	if err := music.history.AskUndo(book.ID); err != nil {
		t.Fatal(err)
	}
	if got := music.done(t, book.ID); got.State != model.StateUndone {
		t.Errorf("book %s: %s", got.State, got.Failed)
	}
	if got := music.library(t); len(got) != len(full) {
		t.Errorf("music differs: %v", got)
	}
	if got := testkit.Tree(t, books.folders[model.RootLibrary]); len(got) != 1 {
		t.Errorf("books: %v", got)
	}
}

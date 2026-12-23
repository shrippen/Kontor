package change_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// added is when the albums came in, by folder.
func (w world) added(t *testing.T) map[string]time.Time {
	t.Helper()
	cards, err := repos.NewAlbums(w.db).Cards()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]time.Time{}
	for _, card := range cards {
		out[card.Folder] = card.Added
	}
	return out
}

// An import notes the day the album came, also where one was before that
// the owner took away by hand. Beets alone did that until now, so no album
// Kontor stored counted as new.
func TestImportNotesDay(t *testing.T) {
	const folder = "Artist/[2018] Album"
	w := newWorld(t)
	old := time.Unix(1_500_000_000, 0)
	if err := repos.NewAlbums(w.db).Note([]model.Note{{Folder: folder, Added: old}}); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(w.planned(t, ".flac").ID); err != nil {
		t.Fatal(err)
	}
	if got := w.added(t)[folder]; time.Since(got) > time.Hour {
		t.Errorf("added %v", got)
	}
}

// A replacement keeps the day of the album whose place it takes, in the same
// folder and in another.
func TestReplaceKeepsDay(t *testing.T) {
	for _, to := range replaceTargets {
		w := newWorld(t)
		w.oldAlbum(t)
		planned := w.plannedReplace(t, to)
		old := time.Unix(1_500_000_000, 0)
		if err := repos.NewAlbums(w.db).Note([]model.Note{{Folder: oldFolder, Added: old}}); err != nil {
			t.Fatal(err)
		}
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		if got := w.added(t)[to]; !got.Equal(old) {
			t.Errorf("%s: added %v", to, got)
		}
	}
}

// Undoing a replacement leaves what was known about the old album as it was:
// its day and source, or that nothing is known.
func TestReplaceUndoKeepsNote(t *testing.T) {
	old := model.Note{Folder: oldFolder, Added: time.Unix(1_500_000_000, 0), Source: "MusicBrainz"}
	for name, notes := range map[string][]model.Note{"known": {old}, "unknown": nil} {
		for where, to := range replaceTargets {
			w := newWorld(t)
			w.oldAlbum(t)
			planned := w.plannedReplace(t, to)
			if err := repos.NewAlbums(w.db).Note(notes); err != nil {
				t.Fatal(err)
			}
			if err := w.good().Apply(planned.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := w.good().Undo(planned.ID); err != nil {
				t.Fatal(err)
			}

			var added int64
			var source string
			err := w.db.QueryRow("SELECT added, source FROM album_notes WHERE folder = ?", oldFolder).Scan(&added, &source)
			if notes == nil && !errors.Is(err, sql.ErrNoRows) {
				t.Errorf("%s, %s: noted %d %q (%v)", name, where, added, source, err)
			}
			if notes != nil && (err != nil || added != old.Added.Unix() || source != old.Source) {
				t.Errorf("%s, %s: %d %q (%v)", name, where, added, source, err)
			}
		}
	}
}

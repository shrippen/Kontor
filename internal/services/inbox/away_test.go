package inbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// loseMark takes the mark out of the inbox, as another disk has none; back puts
// it back.
func (w *waitWorld) loseMark(t *testing.T) (back func()) {
	t.Helper()
	path := filepath.Join(w.folders[model.RootInbox], scan.InboxMarkName)
	mark, err := os.ReadFile(path)
	must(t, err)
	must(t, os.Remove(path))
	return func() { must(t, os.WriteFile(path, mark, 0o644)) }
}

// waits makes sure the album has no problem of its own and Kontor says why
// nothing is stored.
func (w *waitWorld) waits(t *testing.T, folder, when string, previews int) {
	t.Helper()
	if problem := w.row(t, folder).Problem; problem.Any() {
		t.Errorf("%s: problem %q", when, problem)
	}
	list, err := w.changes.List(10)
	must(t, err)
	if len(list) != previews {
		t.Errorf("%s: %d changes, want %d", when, len(list), previews)
	}
	if why, _ := w.Refused(); why == "" && w.Stalled() == "" {
		t.Errorf("%s: nothing said", when)
	}
}

// Without the mark of the inbox a pass stores nothing and blames no album: the
// next one with it takes the sure album in (#395).
func TestPassInboxAway(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	back := w.loseMark(t)
	for range 2 {
		if err := w.Pass(context.Background(), quietNow(), AlsoImport); err == nil {
			t.Error("no error")
		}
		w.waits(t, "auto/Fog", "away", 0)
	}

	back()
	must(t, w.Pass(context.Background(), quietNow(), AlsoImport))
	if w.row(t, "auto/Fog").Folder != "" || w.audioIn(t) != 1 {
		t.Errorf("not taken in: %+v", w.row(t, "auto/Fog"))
	}
}

// The same for what the owner asks: the preview he has stays good.
func TestStoreInboxAway(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	must(t, w.takeAsked(context.Background(), ask{kind: askPreview, folder: "preview/Fog", wish: wish{previewWish: previewWish{Release: foggy}}}))
	planned, err := w.changes.Planned("preview/Fog")
	must(t, err)
	store := ask{kind: askStore, folder: "preview/Fog", wish: wish{Change: planned.ID}}

	back := w.loseMark(t)
	if err := w.takeAsked(context.Background(), store); err == nil {
		t.Error("store: no error")
	}
	w.waits(t, "preview/Fog", "store", 1)
	move := ask{kind: askMove, folder: "preview/Fog", wish: wish{Lane: "bootleg"}}
	if err := w.shelveLocked(context.Background(), w.row(t, "preview/Fog"), move); err == nil {
		t.Error("move: no error")
	}
	w.waits(t, "preview/Fog", "move", 1)

	back()
	must(t, w.takeAsked(context.Background(), store))
	if w.audioIn(t) != 1 {
		t.Error("not stored")
	}
}

// A split is not tried either.
func TestSplitInboxAway(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "preview/Fog/02.flac"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}, "ALBUMARTIST": {"Bob"}, "TITLE": {"Two"}})
	w.pass(t, quietNow())
	row := w.row(t, "preview/Fog")
	if !divisible(row) {
		t.Fatalf("not divisible: %+v", row)
	}

	w.loseMark(t)
	if err := w.splitLocked(context.Background(), row, w.seen(row)); err == nil {
		t.Error("no error")
	}
	w.waits(t, "preview/Fog", "split", 0)
}

// Without its disk the inbox looks empty. That forgets no search and nothing the
// owner assigned; the page says what is missing, until the disk is back.
func TestPassAwayForgetsNothing(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	must(t, w.matches.SetPairing(model.Pairing{Folder: "preview/Fog", Release: foggy}))
	inbox := w.folders[model.RootInbox]
	disk := filepath.Join(t.TempDir(), "disk")
	must(t, os.Rename(inbox, disk))
	must(t, os.Mkdir(inbox, 0o755))

	if err := w.Pass(context.Background(), quietNow(), OnlySearch); err == nil {
		t.Error("no error")
	}
	if w.Stalled() == "" {
		t.Error("nothing said")
	}
	pairs, err := w.matches.Pairings()
	must(t, err)
	if len(pairs) != 1 || w.row(t, "preview/Fog").Folder == "" {
		t.Errorf("forgotten: %d assignments, row %+v", len(pairs), w.row(t, "preview/Fog"))
	}

	must(t, errors.Join(os.Remove(inbox), os.Rename(disk, inbox)))
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	if why := w.Stalled(); why != "" {
		t.Errorf("still said: %s", why)
	}
}

// unplug takes the disk of the inbox away, leaving its empty mount point, once
// MusicBrainz is asked for path; plug brings it back.
func (w *waitWorld) unplug(t *testing.T, path string) (plug func()) {
	t.Helper()
	inbox := w.folders[model.RootInbox]
	disk := filepath.Join(t.TempDir(), "disk")
	w.onAsk = func(asked string) {
		if asked == path {
			w.onAsk = nil
			must(t, errors.Join(os.Rename(inbox, disk), os.Mkdir(inbox, 0o755)))
		}
	}
	return func() { must(t, errors.Join(os.Remove(inbox), os.Rename(disk, inbox))) }
}

// A disk that goes in the middle of a pass is no album's fault (#422).
func TestInboxGoesDuringSearch(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	// Two albums nobody has searched yet.
	albums := []string{"preview/Gale", "preview/Hail"}
	for _, folder := range albums {
		name := filepath.Base(folder)
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, "01.flac"), model.Tags{"ALBUM": {name}, "ARTIST": {"Bob"}, "TITLE": {"One"}})
	}
	plug := w.unplug(t, "/release")

	if err := w.Pass(context.Background(), quietNow(), OnlySearch); err == nil {
		t.Error("no error")
	}
	for _, folder := range albums {
		if problem := w.row(t, folder).Problem; problem.Any() {
			t.Errorf("%s: problem %q", folder, problem)
		}
	}
	if w.Stalled() == "" || !w.unread() {
		t.Error("nothing said, or not to be looked at again")
	}

	plug()
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	for _, folder := range albums {
		if row := w.row(t, folder); w.Stalled() != "" || row.Folder == "" || row.Problem.Any() {
			t.Errorf("%s: after: %q %+v", folder, w.Stalled(), row)
		}
	}
}

// Nor one that goes while an album is taken in: its files are not there to plan.
func TestInboxGoesDuringImport(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	row := w.row(t, "auto/Fog")
	w.unplug(t, "")
	w.onAsk("") // now

	if err := w.importOne(context.Background(), row, foggy); err == nil {
		t.Error("no error")
	}
	w.waits(t, "auto/Fog", "import", 0)
}

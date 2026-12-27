package history_test

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/history"
	"kontor/internal/services/jobs"
)

// counting is a world whose trashes are counted, with the queue served.
func counting(t *testing.T) world {
	t.Helper()
	w := newWorld(t).serving(t)
	looks := world{queue: jobs.New()}.serving(t)
	w.history.UseCounts(looks.queue)
	return w
}

func (w world) trash(t *testing.T, filter history.TrashFilter) history.TrashList {
	t.Helper()
	list, err := w.history.Trash(filter, 1)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// counted asks until a list satisfies ok: each call has the trash looked at.
func (w world) counted(t *testing.T, ok func(history.TrashList) bool) history.TrashList {
	t.Helper()
	var list history.TrashList
	w.until(t, func() bool {
		list = w.trash(t, history.TrashFilter{})
		return !list.Counting && ok(list)
	})
	return list
}

func (w world) emptyTrash(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(w.folders[model.RootTrash])
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(w.folders[model.RootTrash], entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	at := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// firstCounted says whether the newest row is counted and is not of change id.
func firstCounted(l history.TrashList, not int64) bool {
	return len(l.Rows) == 1 && l.Rows[0].ID != not && l.Rows[0].Counted == history.CountDone
}

// An import shows with its originals; files no change tells of are summed, and
// Kontor's own are not.
func TestTrash(t *testing.T) {
	w := counting(t)
	c := w.imported(t)
	trash := w.folders[model.RootTrash]
	put(t, trash, "stray/a.txt", "12345")
	put(t, trash, "stray/.kontor-half", "x")
	put(t, trash, ".lock", "")

	got := w.counted(t, func(l history.TrashList) bool { return firstCounted(l, 0) })
	row := got.Rows[0]
	if row.ID != c.ID || row.Reason != history.TrashImported || row.Held.Files != 2 || row.Held.Bytes == 0 || row.Action != history.ActionUndo {
		t.Errorf("row %+v", row)
	}
	if len(got.Bins) != 1 || got.Bins[0].Dir != trash || got.Bins[0].Loose != (history.Held{Files: 1, Bytes: 5}) || got.Total != 1 {
		t.Errorf("bins %+v, total %d", got.Bins, got.Total)
	}

	other := w.trash(t, history.TrashFilter{Reason: history.TrashEdited})
	if len(other.Rows) != 0 || other.Total != 1 || other.Reasons[history.TrashImported] != 1 {
		t.Errorf("filtered %+v", other)
	}
}

// Put back, a change is gone from the list; the copies the undo put away show
// instead, with no way back.
func TestTrashPutBack(t *testing.T) {
	w := counting(t)
	c := w.imported(t)
	if err := w.history.AskUndo(c.ID); err != nil {
		t.Fatal(err)
	}
	w.done(t, c.ID)
	// The undo itself put the copies there.
	got := w.counted(t, func(l history.TrashList) bool { return firstCounted(l, c.ID) })
	if got.Rows[0].Reason != history.TrashUndone || got.Rows[0].Action != history.ActionNone {
		t.Errorf("after the undo: %+v", got.Rows[0])
	}
}

// What was emptied by hand is not listed.
func TestTrashEmptied(t *testing.T) {
	w := counting(t)
	w.imported(t)
	w.counted(t, func(l history.TrashList) bool { return len(l.Rows) == 1 })
	w.emptyTrash(t)

	got := w.counted(t, func(l history.TrashList) bool { return len(l.Rows) == 0 })
	if got.Total != 0 || got.Bins[0].Loose.Files != 0 {
		t.Errorf("list %+v", got)
	}
}

// Nobody has looked yet: the page does not wait, and a preview is no row.
func TestTrashWaits(t *testing.T) {
	w := newWorld(t)
	w.history.UseCounts(jobs.New()) // never served
	w.imported(t)

	got := w.trash(t, history.TrashFilter{})
	if !got.Counting || len(got.Rows) != 1 || got.Rows[0].Counted != history.CountWaiting || !got.ReadOnly {
		t.Errorf("list %+v", got)
	}
	music := model.MusicLibrary
	if of := w.trash(t, history.TrashFilter{Library: &music}); len(of.Rows) != 1 {
		t.Errorf("of the music: %+v", of)
	}
	absent := "books"
	if of := w.trash(t, history.TrashFilter{Library: &absent}); len(of.Rows) != 0 || len(of.Bins) != 0 {
		t.Errorf("of another: %+v", of)
	}
}

// A trash that went with its disk is not one emptied by hand.
func TestTrashAway(t *testing.T) {
	w := counting(t)
	w.imported(t)
	w.counted(t, func(list history.TrashList) bool { return len(list.Rows) == 1 })

	for _, root := range []model.Root{model.RootLibrary, model.RootTrash} {
		if err := os.Rename(w.folders[root], w.folders[root]+"-disk"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(w.folders[model.RootLibrary], 0o755); err != nil {
		t.Fatal(err)
	}
	list := w.counted(t, func(list history.TrashList) bool { return list.Bins[0].Wrong != "" })
	if len(list.Rows) != 1 || list.Rows[0].Counted != history.CountFailed {
		t.Errorf("%+v", list)
	}
}

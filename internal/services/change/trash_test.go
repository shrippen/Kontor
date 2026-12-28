package change_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// A folder thrown away in the second another of its name was goes beside it in
// the trash, and each comes back as it was (#183).
func TestSameNameSameSecond(t *testing.T) {
	w := newWorld(t)
	inbox := w.folders[model.RootInbox]

	// The second folder of the name holds other files than the first.
	throw := func(tracks int) (model.Change, map[string]string) {
		t.Helper()
		testkit.Album(t, w.folders, shelfFolder, ".flac", tracks)
		was := testkit.Tree(t, filepath.Join(inbox, shelfFolder))
		planned := w.plannedShelve(t, targets()["trash"])
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatal(err)
		}
		return planned, was
	}
	first, one := throw(1)
	second, two := throw(2)

	for _, c := range []struct {
		change model.Change
		was    map[string]string
	}{{second, two}, {first, one}} {
		if _, err := w.good().Undo(c.change.ID); err != nil {
			t.Fatal(err)
		}
		if got := testkit.Tree(t, filepath.Join(inbox, shelfFolder)); !maps.Equal(got, c.was) {
			t.Errorf("after undo of %d: %v, want %v", c.change.ID, got, c.was)
		}
		if err := os.RemoveAll(filepath.Join(inbox, shelfFolder)); err != nil {
			t.Fatal(err)
		}
	}
}

// An album edited twice at one time keeps both earlier files in the trash.
func TestEditSameTime(t *testing.T) {
	w := newWorld(t)
	first := w.edited(t, ".flac")
	before := w.library(t)
	if err := w.good().Apply(first.ID); err != nil {
		t.Fatal(err)
	}

	found, err := scan.Here(w.folders, model.Place{Root: model.RootLibrary, Rel: editFolder})
	if err != nil {
		t.Fatal(err)
	}
	var wishes []plan.Wish
	for _, track := range found.Tracks {
		wishes = append(wishes, plan.Wish{Track: track, Sum: w.sum(t, track.Place), Tags: model.Tags{"GENRE": {"Blues"}}})
	}
	again, err := plan.Edit("Fog – Ann", editFolder, wishes, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.good().Preview(again, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(second.ID); err != nil {
		t.Fatal(err)
	}

	for _, id := range []int64{second.ID, first.ID} {
		if _, err := w.good().Undo(id); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.library(t); !maps.Equal(got, before) {
		t.Errorf("library %v, want %v", got, before)
	}
}

// A place of the trash taken between the preview and the run is left alone.
func TestTrashTakenLater(t *testing.T) {
	w := newWorld(t)
	w.shelf(t)
	planned := w.plannedShelve(t, targets()["trash"])
	to := filepath.Join(w.folders[model.RootTrash], planned.Steps[0].To.Rel)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("another's"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := w.good().Apply(planned.ID); err == nil {
		t.Error("carried out")
	}
	if got, err := os.ReadFile(to); err != nil || string(got) != "another's" {
		t.Errorf("%q, %v", got, err)
	}
}

// Without its trash a preview still names the album in the library first: an
// import from the inbox is told apart by that.
func TestNoTrashAlbumThere(t *testing.T) {
	const album = "Artist/[2018] Album"
	w := newWorld(t)
	imp := w.plannedAs(t, ".flac", "new", album)
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], album, "x.flac"), nil)
	if err := os.RemoveAll(w.folders[model.RootTrash]); err != nil {
		t.Fatal(err)
	}
	imp = plan.Clear(imp, "new", time.Now())

	if _, err := w.good().Preview(imp, model.OriginOwner); !errors.Is(err, change.ErrTaken) {
		t.Errorf("preview: %v, want the album there", err)
	}
}

// A trash that is a link to another disk is read there, not taken for empty.
func TestTrashLinked(t *testing.T) {
	w := newWorld(t)
	trash := w.folders[model.RootTrash]
	if err := os.MkdirAll(trash, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trash, "a.flac"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(trash, trash+"-disk"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(trash+"-disk", trash); err != nil {
		t.Fatal(err)
	}

	files, _, err := w.good().Trash(t.Context())
	if err != nil || files["a.flac"] != 3 || len(files) != 1 {
		t.Errorf("%v %v, want a.flac", files, err)
	}
}

// A count that is called off ends with the ctx.
func TestTrashCalledOff(t *testing.T) {
	w := newWorld(t)
	if err := os.MkdirAll(w.folders[model.RootTrash], 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := w.good().Trash(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("called off: %v", err)
	}
}

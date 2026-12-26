package inbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// bootlegWorld has the folder bootleg/Live with these tags, and "Ann – Fog"
// in the library.
func bootlegWorld(t *testing.T, tags model.Tags) *waitWorld {
	t.Helper()
	w := newWait(t)
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "bootleg/Live/01.flac"), tags)
	err := w.albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", Tracks: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// there is what the row of bootleg/Live says of the library.
func (w *waitWorld) there(t *testing.T) *There {
	t.Helper()
	rows, err := w.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Folder == "bootleg/Live" {
			return r.There
		}
	}
	t.Fatalf("rows %+v: no bootleg/Live", rows)
	return nil
}

// A bootleg of the artist and title of an album of the library is there
// already (E-10), by the tags its files are stored with (#192).
func TestBootlegThere(t *testing.T) {
	for _, c := range []struct {
		name, artist, albumArtist, title string
		want                             bool
	}{
		{"same names", "", "Ann", "Fog", true},
		{"other spelling", "", "ANN", "  fog ", true},
		{"track artist only", "Ann", "", "Fog", true},
		{"other artist, same title", "", "Bea", "Fog", false},
		{"same artist, other title", "", "Ann", "Rain", false},
		{"no artist", "", "", "Fog", false},
		{"no title", "", "Ann", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tags := model.Tags{model.TagTitle: {"One"}}
			for name, value := range map[string]string{model.TagArtist: c.artist, model.TagAlbumArtist: c.albumArtist, model.TagAlbum: c.title} {
				if value != "" {
					tags[name] = []string{value}
				}
			}
			w := bootlegWorld(t, tags)
			w.pass(t, quietNow())

			got := w.there(t)
			if (got != nil) != c.want {
				t.Fatalf("there %+v, want %v", got, c.want)
			}
			if got != nil && (got.Folder != "Ann/Fog" || got.Kind != ThereNames || got.New.Tracks != 1) {
				t.Errorf("there %+v: want Ann/Fog by its names, with the sound to compare", got)
			}
		})
	}
}

// The preview of such a bootleg says it too, and offers nothing but to store
// it: no release, whatever ID the files carry.
func TestBootlegTherePreview(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}, model.TagTitle: {"One"}, model.TagReleaseID: {"r-9"}})
	w.pass(t, quietNow())

	if _, err := w.Preview(context.Background(), "bootleg/Live", "", model.OriginOwner); err != nil {
		t.Fatal(err)
	}
	got := w.there(t)
	if got == nil || got.Folder != "Ann/Fog" || got.Release != "" || !got.Twice() {
		t.Errorf("there %+v: want Ann/Fog, no release, a second copy", got)
	}
}

// What the files say is kept in memory only: a pass after a start reads it
// again, and one after a change of the tags, the new one.
func TestBootlegThereAgain(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	w.pass(t, quietNow())

	w.bootlegs = bootlegs{}
	w.pass(t, quietNow())
	if w.there(t) == nil {
		t.Error("after a start: not there")
	}

	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "bootleg/Live/01.flac"), model.Tags{model.TagAlbum: {"Rain at night"}, model.TagAlbumArtist: {"Ann"}})
	w.pass(t, quietNow())
	if got := w.there(t); got != nil {
		t.Errorf("after the tags changed: there %+v", got)
	}
}

// A bootleg never replaces or completes the album it warns of: it is no
// release of it, so its empty one must not pass for that of the album.
func TestBootlegNeverReplaces(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}, model.TagTitle: {"One"}})
	w.pass(t, quietNow())
	served(t, w.Service)

	for name, mode := range map[string]prepare.PreviewMode{"replace": prepare.PreviewReplace, "join": prepare.PreviewJoin} {
		if err := w.AskPreview("bootleg/Live", "", mode, "Ann/Fog"); !errors.Is(err, prepare.ErrNoThere) {
			t.Errorf("AskPreview %s: %v, want ErrNoThere", name, err)
		}
		if err := w.confirm("bootleg/Live", "Ann/Fog", ""); !errors.Is(err, prepare.ErrNoThere) {
			t.Errorf("confirm before %s: %v, want ErrNoThere", name, err)
		}
	}
	for name, preview := range map[string]func(context.Context, string, string) (prepare.Preview, error){"replace": w.PreviewReplace, "join": w.PreviewJoin} {
		if _, err := preview(context.Background(), "bootleg/Live", ""); !errors.Is(err, prepare.ErrNoThere) {
			t.Errorf("Preview %s: %v, want ErrNoThere", name, err)
		}
	}
}

// spoil puts a file into bootleg/Live that no tags can be read of.
func (w *waitWorld) spoil(t *testing.T, name string) {
	t.Helper()
	path := filepath.Join(w.folders[model.RootInbox], "bootleg/Live", name)
	if err := os.WriteFile(path, []byte("no audio"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A broken file beside good ones does not hide the names of the album.
func TestBootlegThereBroken(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	w.spoil(t, "00.flac")
	w.pass(t, quietNow())

	if w.there(t) == nil {
		t.Error("not there")
	}
}

// A read that yields no track says nothing lasting: the drive may be gone for
// a moment, and the warning must come back with it.
func TestBootlegUnreadable(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	current, err := w.holding(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	inbox := w.folders[model.RootInbox]
	if err := os.Rename(inbox, inbox+".gone"); err != nil {
		t.Fatal(err)
	}
	w.readBootleg(current["bootleg/Live"])
	if err := os.Rename(inbox+".gone", inbox); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())

	if w.there(t) == nil {
		t.Error("not there")
	}
}

// A moved row is shown at once; so it warns at once, not only once the next
// pass has found the folder quiet.
func TestBootlegThereMoved(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	current, err := w.holding(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	row := current["bootleg/Live"]
	row.Folder, row.Candidates = "prepare/Live", []model.Candidate{{ByFingerprint: true}}

	if err := w.carry(context.Background(), row, "bootleg/Live"); err != nil {
		t.Fatal(err)
	}
	if w.there(t) == nil {
		t.Error("not there")
	}
}

// What was read of a folder is forgotten once it is gone.
func TestBootlegForgotten(t *testing.T) {
	w := bootlegWorld(t, model.Tags{model.TagAlbum: {"Fog"}, model.TagAlbumArtist: {"Ann"}})
	w.pass(t, quietNow())

	lane := filepath.Join(w.folders[model.RootInbox], "bootleg")
	if err := os.Rename(filepath.Join(lane, "Live"), filepath.Join(lane, "Other")); err != nil {
		t.Fatal(err)
	}
	w.pass(t, quietNow())

	if _, ok := w.bootlegs.by["bootleg/Live"]; ok || len(w.bootlegs.by) != 1 {
		t.Errorf("read of %d folders, want only bootleg/Other", len(w.bootlegs.by))
	}
}

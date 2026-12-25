package inbox

import (
	"context"
	"path/filepath"
	"testing"

	"kontor/internal/model"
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

package library_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// numbered is a track whose title is the name of its file.
type numbered struct {
	name, disc, track string
}

// albumOf is editing with these tracks as the album, and a track in each
// folder below, an album of its own.
func albumOf(t *testing.T, tracks []numbered, below ...string) world {
	t.Helper()
	w := editable(t)
	for _, track := range tracks {
		tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {track.name}}
		if track.disc != "" {
			tags["DISCNUMBER"] = []string{track.disc}
		}
		if track.track != "" {
			tags["TRACKNUMBER"] = []string{track.track}
		}
		w.audio(t, editFolder+"/"+track.name, tags)
	}
	for _, name := range below {
		w.audio(t, editFolder+"/"+name, model.Tags{"TITLE": {name}})
	}
	w.scan(t, library.Result{Albums: 1 + len(below), Read: 1 + len(below)})
	return w
}

var byNumber = []numbered{{name: "1.flac", track: "1"}, {name: "2.flac", track: "2"}, {name: "10.flac", track: "10"}}

// The catalogue lists tracks by disc and number, the folder by name. Where
// the two differ, the album is edited all the same (#178).
func TestEditOrder(t *testing.T) {
	for name, c := range map[string]struct {
		tracks []numbered
		below  []string // audio in folders below, which are albums of their own
	}{
		"numbers":       {tracks: byNumber},
		"no numbers":    {tracks: []numbered{{name: "1.flac"}, {name: "2.flac"}, {name: "10.flac"}}},
		"some numbers":  {tracks: []numbered{{name: "a.flac", track: "1"}, {name: "b.flac"}}},
		"discs":         {tracks: []numbered{{name: "a.flac", disc: "2", track: "1"}, {name: "b.flac", disc: "1", track: "2"}, {name: "c.flac", disc: "1", track: "1"}}},
		"folders below": {tracks: byNumber, below: []string{"CD2/1.flac"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := albumOf(t, c.tracks, c.below...)

			form, err := w.library.Form(editFolder)
			if err != nil {
				t.Fatal(err)
			}
			want := w.untouched(t)
			want.Album["LABEL"] = "New"
			last := len(form.Tracks) - 1
			want.Tracks[last]["TITLE"] = "Last"

			if err := w.library.AskEdit(editFolder, want); err != nil {
				t.Fatal(err)
			}
			edit := w.settled(t)
			if edit.Failed != nil || edit.Originals != len(c.tracks) {
				t.Fatalf("preview: %+v", edit)
			}
			if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
				t.Fatal(err)
			}
			if edit = w.settled(t); edit.Failed != nil {
				t.Fatal(edit.Failed)
			}
			for i, track := range form.Tracks {
				title := track.File
				if i == last {
					title = "Last"
				}
				tags := w.tags(t, track.File)
				if got := fmt.Sprint(tags["TITLE"], tags["LABEL"]); got != fmt.Sprintf("[%s] [New]", title) {
					t.Errorf("%s: %s", track.File, got)
				}
			}
		})
	}
}

// Whatever the order, a folder that is no longer what the catalogue holds is
// not written.
func TestEditOrderStale(t *testing.T) {
	for name, alter := range map[string]func(t *testing.T, w world){
		"names swapped": func(t *testing.T, w world) {
			one, two, aside := w.path(editFolder+"/1.flac"), w.path(editFolder+"/2.flac"), w.path(editFolder+"/aside")
			for _, move := range [][2]string{{one, aside}, {two, one}, {aside, two}} {
				if err := os.Rename(move[0], move[1]); err != nil {
					t.Fatal(err)
				}
			}
		},
		// The order of the tracks stays, so only their names tell.
		"names moved on": func(t *testing.T, w world) {
			for _, move := range [][2]string{{"2.flac", "3.flac"}, {"10.flac", "2.flac"}} {
				if err := os.Rename(w.path(editFolder+"/"+move[0]), w.path(editFolder+"/"+move[1])); err != nil {
					t.Fatal(err)
				}
			}
		},
		"other tags": func(t *testing.T, w world) {
			w.audio(t, editFolder+"/2.flac", model.Tags{"TITLE": {"mine"}})
		},
		"new file": func(t *testing.T, w world) {
			w.audio(t, editFolder+"/3.flac", model.Tags{"TITLE": {"3.flac"}})
		},
		"file gone": func(t *testing.T, w world) {
			if err := os.Remove(w.path(editFolder + "/10.flac")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := albumOf(t, byNumber)
			want := w.untouched(t)
			want.Album["LABEL"] = "New"
			alter(t, w)
			before := testkit.Tree(t, w.folders[model.RootLibrary])

			if err := w.library.AskEdit(editFolder, want); err != nil {
				t.Fatal(err)
			}
			if edit := w.settled(t); !errors.Is(edit.Failed, library.ErrStale) || edit.Planned != 0 {
				t.Errorf("%+v", edit)
			}
			if !maps.Equal(testkit.Tree(t, w.folders[model.RootLibrary]), before) {
				t.Error("wrote")
			}
		})
	}
}

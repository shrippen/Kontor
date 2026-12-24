package library_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// told are the hints as "folder: kind", sorted.
func (w world) told(t *testing.T) string {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hints {
		if h.Kind != model.HintCover && h.Kind != model.HintYear && h.Kind != model.HintNoID {
			out = append(out, h.Card.Folder+": "+string(h.Kind))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// A folder nobody may look into does not end the scan. What the catalogue has of it
// stays; an album elsewhere that is gone goes, a new one comes.
func TestScanShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := worldWith(t, "$albumartist/$album/$title")
		one := func(folder, album, title string) {
			w.audio(t, folder+"/1.flac", model.Tags{"ALBUM": {album}, "ALBUMARTIST": {"Ann"}, "TITLE": {title}, "TRACKNUMBER": {"1"}, "TRACKTOTAL": {"1"}})
		}
		one("Ann/Fog", "Fog", "a")
		one("Ann/Sea", "Sea", "b")
		one("Ann/Old", "Old", "c")
		w.scan(t, library.Result{Albums: 3, Read: 3})

		testkit.Close(t, w.path("Ann/Fog"))
		if err := os.RemoveAll(w.path("Ann/Old")); err != nil {
			t.Fatal(err)
		}
		one("Ann/New", "New", "d")
		for range 2 {
			if _, err := w.library.Scan(t.Context()); err != nil {
				t.Fatal(err)
			}
			folders, err := w.albums.Folders()
			if slices.Sort(folders); err != nil || !slices.Equal(folders, []string{"Ann/Fog", "Ann/New", "Ann/Sea"}) {
				t.Errorf("%q %v", folders, err)
			}
			if shut, err := w.library.Shut(); err != nil || !slices.Equal(shut, model.Shut{"Ann/Fog"}) {
				t.Errorf("%q %v", shut, err)
			}
		}
		// Nor is a file in it damaged.
		if checked, damaged, err := w.library.CheckSound(t.Context()); err != nil || checked != 2 || damaged != 0 {
			t.Errorf("%d checked, %d damaged, %v", checked, damaged, err)
		}

		if err := os.Chmod(w.path("Ann/Fog"), 0o755); err != nil {
			t.Fatal(err)
		}
		w.scan(t, library.Result{Albums: 3})
		if shut, err := w.library.Shut(); err != nil || shut != nil {
			t.Errorf("%q %v", shut, err)
		}
	})
}

// Nothing new is concluded from what cannot be seen: the one copy left to see is no
// copy, no folder is left over, no place is free, and no track is missing.
func TestHintsShut(t *testing.T) {
	const release = "11111111-1111-4111-8111-111111111111"
	for name, c := range map[string]struct {
		files map[string]model.Tags
		shut  string
		after string // the hints; before, there are others
	}{
		"the copy": {files: map[string]model.Tags{
			"Ann/Fog": {"ALBUM": {"Fog"}, "MUSICBRAINZ_ALBUMID": {release}}, "Bob/Fog": {"ALBUM": {"Fog"}, "ALBUMARTIST": {"Bob"}, "MUSICBRAINZ_ALBUMID": {release}},
		}, shut: "Bob"},
		"the place":      {files: map[string]model.Tags{"x": {"ALBUM": {"Fog"}}, "Ann/Sea": {"ALBUM": {"Sea"}}}, shut: "Ann"},
		"the other disc": {files: map[string]model.Tags{"Ann/Fog/CD1": {"ALBUM": {"Fog/CD1"}, "TRACKTOTAL": {"2"}}, "Ann/Fog/CD2": {"ALBUM": {"Fog/CD2"}}}, shut: "Ann/Fog/CD2", after: "Ann/Fog/CD1: folder"},
		"its own":        {files: map[string]model.Tags{"x": {"ALBUM": {"Fog"}}, "y": {"ALBUM": {"Sea"}}}, shut: "x", after: "y: folder"},
		"another":        {files: map[string]model.Tags{"x": {"ALBUM": {"Fog"}}, "z": {"ALBUM": {"Sea"}}}, shut: "z", after: "x: folder"},
	} {
		t.Run(name, func(t *testing.T) {
			testkit.AsUser(t, func(t *testing.T) {
				w := worldWith(t, "$albumartist/$album/$title")
				for folder, tags := range c.files {
					full := model.Tags{"ALBUMARTIST": {"Ann"}, "TITLE": {"a"}, "TRACKNUMBER": {"1"}, "TRACKTOTAL": {"1"}}
					for name, value := range tags {
						full[name] = value
					}
					w.audio(t, folder+"/1.flac", full)
				}
				if _, err := w.library.Scan(t.Context()); err != nil {
					t.Fatal(err)
				}
				if got := w.told(t); got == c.after {
					t.Errorf("before: %q", got)
				}
				testkit.Close(t, w.path(c.shut))
				if _, err := w.library.Scan(t.Context()); err != nil {
					t.Fatal(err)
				}
				if got := w.told(t); got != c.after {
					t.Errorf("%q, want %q", got, c.after)
				}
			})
		})
	}
}

// A folder with a cover alone is no leftover while its music may lie in a folder that
// was never read.
func TestLeftoversShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newWorld(t)
		w.audio(t, "Bob/Sea/1.flac", model.Tags{"ALBUM": {"Sea"}})
		w.audio(t, "Ann/Fog/CD1/1.flac", model.Tags{"ALBUM": {"Fog"}})
		if err := os.WriteFile(w.path("Ann/Fog/cover.jpg"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		testkit.Close(t, w.path("Ann/Fog/CD1"))
		if _, err := w.library.Scan(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := w.told(t); strings.Contains(got, string(model.HintBare)) {
			t.Error(got)
		}
		if tree, err := w.library.Tree("Ann/Fog/CD1"); err != nil || !tree.Unread {
			t.Errorf("%+v %v", tree, err)
		}
		if _, empty, err := w.library.Odd(); err != nil || len(empty) != 0 {
			t.Errorf("empty: %q %v", empty, err)
		}
	})
}

// With nothing left to read but shut folders, what is gone may lie on a disk that
// is not mounted; the library itself shut is an error as ever.
func TestScanAllShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w := newWorld(t)
		w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
		w.audio(t, "Bob/Sea/1.flac", model.Tags{"ALBUM": {"Sea"}})
		w.scan(t, library.Result{Albums: 2, Read: 2})
		if err := os.RemoveAll(w.path("Bob")); err != nil {
			t.Fatal(err)
		}
		testkit.Close(t, w.path("Ann"))
		if _, err := w.library.Scan(t.Context()); err == nil {
			t.Error("no music to see, and no error")
		}
		testkit.Close(t, w.path(""))
		if _, err := w.library.Scan(t.Context()); err == nil {
			t.Error("the library is shut, and no error")
		}
		if n := w.count(t, "albums"); n != 2 {
			t.Errorf("%d albums", n)
		}
	})
}

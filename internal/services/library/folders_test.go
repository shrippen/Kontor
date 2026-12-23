package library_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// oddLibrary is scanned: an album with foreign files, music Kontor cannot
// read, lyrics without music, and folders with nothing in them.
func oddLibrary(t *testing.T) world {
	t.Helper()
	w := newWorld(t)
	w.audio(t, "Ann/Fog/01.flac", model.Tags{"ALBUM": {"Fog"}})
	for name, text := range map[string]string{
		"Ann/artist.jpg": "x", "Ann/Fog/cover.jpg": "x", "Ann/Fog/setup.exe": "12345", "Ann/Fog/Scans/Thumbs.db": "x",
		"Bo/Sea/01.dsf": "x", "Cy/Old/01.lrc": "x", ".kontor-library": "x", ".hidden/a.exe": "x",
	} {
		if err := os.MkdirAll(filepath.Dir(w.path(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.path(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(w.path("Di/Nothing/CD1"), 0o755); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	return w
}

// The top shows what lies below at any depth; each scan writes it anew.
func TestTree(t *testing.T) {
	w := oddLibrary(t)
	for range 2 { // each scan writes it anew
		tree, err := w.library.Tree("")
		want := []model.Branch{{Name: "Ann", Folder: "Ann", Albums: 1, Foreign: 2}, {Name: "Bo", Folder: "Bo", Foreign: 1}, {Name: "Cy", Folder: "Cy"}, {Name: "Di", Folder: "Di", Empty: true}}
		if err != nil || !reflect.DeepEqual(tree.Branches, want) {
			t.Errorf("%+v, %v", tree.Branches, err)
		}
		w.scan(t, library.Result{Albums: 1})
	}
}

// A folder shows its own files; one the scan did not see is none.
func TestTreeFolder(t *testing.T) {
	w := oddLibrary(t)
	tree, err := w.library.Tree("Ann/Fog")
	if err != nil || !tree.Album || len(tree.Branches) != 1 || len(tree.Files) != 3 || !tree.Foreign["setup.exe"] || tree.Foreign["cover.jpg"] {
		t.Errorf("%+v, %v", tree, err)
	}
	if tree, err := w.library.Tree("Di/Nothing/CD1"); err != nil || len(tree.Files) != 0 {
		t.Errorf("%+v, %v", tree, err)
	}
	for _, folder := range []string{"Ann/F", ".hidden", "../Ann"} {
		if _, err := w.library.Tree(folder); !errors.Is(err, library.ErrNoFolder) {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

func TestOdd(t *testing.T) {
	foreign, empty, err := oddLibrary(t).library.Odd()
	if err != nil || len(foreign) != 3 || foreign[0].Name != "setup.exe" || foreign[0].Size != 5 || !slices.Equal(empty, []string{"Di/Nothing/CD1"}) {
		t.Errorf("%+v %q, %v", foreign, empty, err)
	}
}

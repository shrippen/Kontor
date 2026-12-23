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

// touch writes small files into the library, with their folders.
func (w world) touch(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Dir(w.path(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.path(name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// What the scan did not read is never called empty: a hidden folder, a copy
// that broke off.
func TestTreeUnread(t *testing.T) {
	w := newWorld(t)
	w.touch(t, "Old/.alt/01.flac", "Tmp/.kontor-1.flac", "Two/.kontor-2.flac", "Two/CD1/a", "Mix/.kontor-4.flac", "Mix/cover.jpg", "Ann/Fog/.x/a")
	if err := os.Remove(w.path("Two/CD1/a")); err != nil { // CD1 is empty
		t.Fatal(err)
	}
	w.audio(t, "Ann/Fog/01.flac", model.Tags{"ALBUM": {"Fog"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})

	if rest, err := w.albums.Leftovers(); err != nil || len(rest) != 0 {
		t.Errorf("proposed for the trash: %v, %v", rest, err)
	}
	if _, empty, err := w.library.Odd(); err != nil || !slices.Equal(empty, []string{"Two/CD1"}) {
		t.Errorf("empty %q, %v", empty, err)
	}
	tree, err := w.library.Tree("")
	if err != nil || len(tree.Branches) != 5 {
		t.Fatalf("%+v, %v", tree, err)
	}
	for _, b := range tree.Branches {
		if b.Empty || !b.Unread {
			t.Errorf("%+v", b)
		}
	}
	for _, folder := range []string{"Old", "Tmp", "Two", "Mix", "Ann/Fog"} {
		if tree, err := w.library.Tree(folder); err != nil || !tree.Unread {
			t.Errorf("%s: %+v, %v", folder, tree, err)
		}
	}
}

// Between two scans the catalogue of albums moves on: a folder that lost its
// album still holds its foreign file, one that got an album is not empty.
func TestTreeAfterScan(t *testing.T) {
	w := oddLibrary(t)
	if err := w.albums.Drop([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	if err := w.albums.Put([]model.Entry{{Album: model.Album{Folder: "Di/Nothing/CD1/Sea"}}}); err != nil {
		t.Fatal(err)
	}

	tree, err := w.library.Tree("")
	if err != nil || len(tree.Branches) == 0 || tree.Branches[0].Name != "Ann" || tree.Branches[0].Empty {
		t.Errorf("%+v, %v", tree.Branches, err)
	}
	if tree, err := w.library.Tree("Ann/Fog"); err != nil || len(tree.Files) != 1 || tree.Files[0].Name != "setup.exe" {
		t.Errorf("%+v, %v", tree, err)
	}
	if _, empty, err := w.library.Odd(); err != nil || len(empty) != 0 {
		t.Errorf("empty %q, %v", empty, err)
	}
}

// Kontor's own mark at the top is no unfinished copy; one beside it is.
func TestTreeMark(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/01.flac", model.Tags{"ALBUM": {"Fog"}})
	w.touch(t, ".kontor-library", "Sub/.kontor-library")
	for i, unread := range []bool{false, true} {
		w.scan(t, library.Result{Albums: 1, Read: 1 - i})
		if tree, err := w.library.Tree(""); err != nil || tree.Unread != unread {
			t.Errorf("unread %v, want %v, %v", tree.Unread, unread, err)
		}
		if sub, err := w.library.Tree("Sub"); err != nil || !sub.Unread {
			t.Errorf("a mark elsewhere: %+v, %v", sub, err)
		}
		w.touch(t, ".kontor-1.flac")
	}
}

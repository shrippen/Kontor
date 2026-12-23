package scan_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Names lists every file of a folder, any kind, subfolders too, with "/"
// paths, and no half written file.
func TestNames(t *testing.T) {
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootInbox], "preview", "a")
	for _, name := range []string{"01.flac", "notes.txt", ".hidden", "CD2/02.flac", "Scans/back.jpg", model.OwnPrefix + "half"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := scan.Names(folders, model.Place{Root: model.RootInbox, Rel: "preview/a"})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []string{".hidden", "01.flac", "CD2/02.flac", "Scans/back.jpg", "notes.txt"}; !slices.Equal(got, want) {
		t.Errorf("names %v, want %v", got, want)
	}
}

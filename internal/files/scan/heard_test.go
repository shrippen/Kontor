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

// A name that starts with dots is music, what macOS lays beside a file is not.
func TestHeardNamesDots(t *testing.T) {
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootInbox], "preview", "a")
	for _, name := range []string{"...One.flac", "._02.flac", "02.flac", model.OwnPrefix + "x.flac", ".x/03.flac", "CD2/...04.flac"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := scan.HeardNames(folders, model.Place{Root: model.RootInbox, Rel: "preview/a"})
	if want := []string{"02.flac", "...One.flac", "CD2/...04.flac"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

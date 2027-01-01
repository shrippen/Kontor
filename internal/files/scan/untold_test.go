package scan

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
)

// Only an MP3 without a frame count that ends inside a frame is untold.
func TestUntold(t *testing.T) {
	dir := t.TempDir()
	folders := files.Folders{model.RootLibrary: dir}
	plain, counted, flac := sample(t, "plain.mp3"), sample(t, "noise.mp3"), sample(t, "noise.flac")

	for name, c := range map[string]struct {
		file string
		data []byte
		want bool
	}{
		"no count, part":  {"a.mp3", plain[:len(plain)-10], true},
		"no count, whole": {"b.mp3", plain, false},
		"counted, cut":    {"c.mp3", counted[:len(counted)/2], false},
		"flac":            {"d.flac", flac[:len(flac)/2], false},
		"misnamed":        {"e.flac", plain[:len(plain)-10], true},
	} {
		if err := os.WriteFile(filepath.Join(dir, c.file), c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := isUntold(folders, model.Place{Root: model.RootLibrary, Rel: c.file})
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
}

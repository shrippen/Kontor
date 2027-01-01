package scan

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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

// The frames tell how long an MP3 without a count is; one that has it, or is
// none, stays as it was read.
func TestRecount(t *testing.T) {
	dir := t.TempDir()
	folders := files.Folders{model.RootLibrary: dir}
	for name, c := range map[string]struct {
		file string
		data []byte
		want time.Duration
		rate int
	}{
		"no count":    {"a.mp3", sample(t, "plain.mp3"), 58 * 576 * time.Second / 16000, 32},
		"counted":     {"b.mp3", sample(t, "noise.mp3"), 0, 0},
		"flac":        {"c.flac", sample(t, "noise.flac"), 0, 0},
		"nothing yet": {"d.mp3", nil, 0, 0},
	} {
		if err := os.WriteFile(filepath.Join(dir, c.file), c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		got := model.Track{Place: model.Place{Root: model.RootLibrary, Rel: c.file}}
		if err := Recount(folders, &got); err != nil || got.Length != c.want || got.Audio.Bitrate != c.rate {
			t.Errorf("%s: %v %d %v, want %v %d", name, got.Length, got.Audio.Bitrate, err, c.want, c.rate)
		}
	}
}

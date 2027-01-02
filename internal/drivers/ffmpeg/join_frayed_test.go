package ffmpeg

import (
	"path/filepath"
	"testing"

	"kontor/internal/testkit"
)

// A part that ends inside a frame is joined up to there.
func TestJoinFrayed(t *testing.T) {
	c := realClient(t)
	dir := t.TempDir()
	whole := makeTone(t, c, filepath.Join(dir, "1.mp3"), 2)
	frayed := Part{File: filepath.Join(dir, "2.mp3"), Name: "2.mp3"}
	testkit.Broken(t, frayed.File, testkit.Faded)
	for name, parts := range map[string][]Part{"last": {whole, frayed}, "first": {frayed, whole}, "alone": {frayed}} {
		if err := c.Join(t.Context(), parts, nil, filepath.Join(t.TempDir(), "book.m4b"), nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

package audio_test

import (
	"path/filepath"
	"testing"

	"kontor/internal/files/audio"
	"kontor/internal/testkit"
)

// The sound of a pipe is not waited for.
func TestSumPipe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "01.flac")
	testkit.Pipe(t, path)
	testkit.Within(t, func() {
		if _, err := audio.Sum(path); err == nil {
			t.Error("a sum of a pipe")
		}
	})
}

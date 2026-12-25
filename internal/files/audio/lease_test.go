package audio_test

import (
	"path/filepath"
	"testing"

	"kontor/internal/files/audio"
	"kontor/internal/testkit"
)

// A file another program holds a lease on is waited for, not refused.
func TestSumLeased(t *testing.T) {
	path := filepath.Join(t.TempDir(), "01.flac")
	testkit.Audio(t, path, nil)
	testkit.Lease(t, path)
	testkit.Within(t, func() {
		if _, err := audio.Sum(path); err != nil {
			t.Error(err)
		}
	})
}

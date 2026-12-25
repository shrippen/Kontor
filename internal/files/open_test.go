package files_test

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
	"kontor/internal/testkit"
)

// A file another program holds a lease on is waited for, not refused.
func TestOpenLeased(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cover.jpg")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	testkit.Lease(t, path)
	testkit.Within(t, func() {
		data, err := files.ReadFile(path)
		if err != nil || string(data) != "x" {
			t.Errorf("%q, %v", data, err)
		}
	})
}

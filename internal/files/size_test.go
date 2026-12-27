package files_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files"
)

// A folder that is itself a link is measured where it leads: a trash may be one.
func TestSizeLinkedFolder(t *testing.T) {
	dir, link := t.TempDir(), filepath.Join(t.TempDir(), "trash")
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("four"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if size, err := files.Size(context.Background(), link); err != nil || size != 4 {
		t.Errorf("%d bytes: %v", size, err)
	}
}

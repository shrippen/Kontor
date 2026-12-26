package prepare

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A run that stops leaves a replacement while the files of the old album are
// summed up.
func TestReplaceStops(t *testing.T) {
	folders := testkit.Folders(t)
	old := filepath.Join(folders[model.RootLibrary], "Ann/Old")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "1.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Planner{folders: folders, albums: repos.NewAlbums(testkit.Database(t))}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := p.replacing(ctx, model.Change{Folder: "Ann/New"}, "Ann/Old"); !errors.Is(err, context.Canceled) {
		t.Errorf("replace: %v", err)
	}
}

package change_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// Sums hashes the files in the order named, names the one that fails and
// stops when the run does.
func TestSums(t *testing.T) {
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootInbox], "Ann", "CD1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	of := func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	}
	folder := model.Place{Root: model.RootInbox, Rel: "Ann"}

	got, err := change.Sums(context.Background(), folders, folder, []string{"CD1/1.txt"})
	if want := []plan.Held{{Name: "CD1/1.txt", Sum: of("one")}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}

	_, err = change.Sums(context.Background(), folders, folder, []string{"CD1/1.txt", "gone.txt"})
	if !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "gone.txt: ") {
		t.Errorf("a file that is gone: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := change.Sums(ctx, folders, folder, []string{"CD1/1.txt"}); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped run: %v", err)
	}
}

// Held hashes every file below a folder, named from it.
func TestHeld(t *testing.T) {
	folders := testkit.Folders(t)
	dir := filepath.Join(folders[model.RootInbox], "Ann", "CD1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("one"))

	got, err := change.Held(context.Background(), folders, model.Place{Root: model.RootInbox, Rel: "Ann"})
	want := []plan.Held{{Name: "CD1/1.txt", Sum: hex.EncodeToString(sum[:])}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}
}

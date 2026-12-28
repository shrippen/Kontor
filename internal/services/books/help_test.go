package books

import (
	"path/filepath"
	"testing"

	"kontor/internal/model"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (w intake) library() string { return w.folders[novels][model.RootLibrary] }

func (w intake) annPath(rel string) string {
	return filepath.Join(w.folders[novels][model.RootLibrary], "Ann", rel)
}

func (w intake) rescan(t *testing.T) {
	t.Helper()
	if _, err := w.Scan(t.Context(), novels, atOnce); err != nil {
		t.Fatal(err)
	}
}

func upTo(n uint64) (out []uint64) {
	for seed := range n {
		out = append(out, seed)
	}
	return out
}

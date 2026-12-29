package library_test

import (
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/library"
)

// A link out of the library is left out; the files after it get their turn.
func TestMeasurePastLinkOut(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.audio(t, "Bob/Sun/1.flac", model.Tags{"ALBUM": {"Sun"}})
	link := filepath.Join(w.folders[model.RootLibrary], "Ann/Fog/1.flac")
	away := filepath.Join(t.TempDir(), "1.flac")
	if err := os.Rename(link, away); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, link); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 2, Read: 2})

	w.library.UsePrinter(rewriting{func(string) {}})
	if n := w.printed(t); n != 1 {
		t.Errorf("%d prints, want 1", n)
	}
	w.library.UseSpectrum(unmeasured{})
	w.measure(t, 1)
}

package bookcare

import (
	"os"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A run that ends as the library cannot be written is told by its page at once, and
// no longer once a run finds it writable.
func TestRunRefused(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w, begin := fixable(t, map[string]string{"A": "\xfc"})
		picks, library := w.picks(t), w.folders[novels][model.RootLibrary]
		t.Cleanup(func() { _ = os.Chmod(library, 0o755) })
		must(t, os.Chmod(library, 0o555))
		begin()
		must(t, w.AskTexts(novels, picks))
		w.fixed()
		if got := w.Refused(); len(got) != 1 || !strings.HasPrefix(got[0], novels+": ") {
			t.Errorf("told %q", got)
		}

		must(t, os.Chmod(library, 0o755))
		must(t, w.AskTexts(novels, picks))
		w.fixed()
		if got := w.Refused(); len(got) != 0 {
			t.Errorf("still told %q", got)
		}
	})
}

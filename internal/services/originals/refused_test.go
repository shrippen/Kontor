package originals

import (
	"os"
	"strings"
	"testing"

	"kontor/internal/testkit"
)

// A retirement that fails as the library of its book cannot be written is told by
// the page of that library at once.
func TestRetireRefused(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s, library, _, _, serve := retiring(t)
		serve()
		t.Cleanup(func() { _ = os.Chmod(library, 0o755) })
		must(t, os.Chmod(library, 0o555))
		press(t, s, "Sea")
		if got := s.Refused(); len(got) != 1 || !strings.HasPrefix(got[0], novels+": ") {
			t.Errorf("told %q", got)
		}
	})
}

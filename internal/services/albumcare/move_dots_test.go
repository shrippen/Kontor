package albumcare_test

import (
	"slices"
	"testing"

	"kontor/internal/services/albumcare"
)

// Music that came after the scan holds its album back, dots before its name
// or not. What macOS lays beside a file does not.
func TestMoveNewDots(t *testing.T) {
	for name, holds := range map[string]bool{"new.flac": true, "...New.flac": true, "._new.flac": false} {
		t.Run(name, func(t *testing.T) {
			w := collection(t)
			w.put(t, "ann/fog/"+name)
			left := slices.ContainsFunc(w.preview(t).Skipped, func(skip albumcare.Skip) bool { return skip.Folder == "ann/fog" })
			if left != holds {
				t.Errorf("held back: %v, want %v", left, holds)
			}
		})
	}
}

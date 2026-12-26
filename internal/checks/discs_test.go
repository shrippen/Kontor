package checks

import (
	"testing"

	"kontor/internal/model"
)

// Folders that differ only in bytes that are not UTF-8 are two; a letter and
// its capital are one, also where only the small one has a sign of its own.
func TestDiscsOtherNames(t *testing.T) {
	discs := DiscsOf(model.Shut{"A\xff/Fog/CD2", "T\u0308/Sea/CD2"})
	for folder, want := range map[string]bool{
		"A\xff/Fog/CD1":    true,
		"A\xfe/Fog/CD1":    false,
		"\u1e97/Sea/CD1":   true,
		"T\u0308/Lake/CD1": false,
	} {
		if got := discs.May(folder); got != want {
			t.Errorf("%+q: %v", folder, got)
		}
	}
}

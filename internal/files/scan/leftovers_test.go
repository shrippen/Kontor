package scan

import (
	"maps"
	"testing"

	"kontor/internal/model"
)

// A folder counts under the topmost folder that holds no album: a whole
// artist of leftovers once, loose files at the root not at all.
func TestLeftovers(t *testing.T) {
	albums := map[string][]model.File{"Ann/Fog": nil}
	bare := map[string]int{".": 1, "Ann": 1, "Ann/Fog/Scans": 2, "Ann/Old": 2, "Ann/Old/Scans": 1, "Bob/Old": 3, "Bob/New/Lyrics": 1}
	want := map[string]int{"Ann/Old": 3, "Bob": 4}
	if got := leftovers(albums, bare); !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

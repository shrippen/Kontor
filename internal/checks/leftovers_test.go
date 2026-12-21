package checks

import (
	"maps"
	"testing"

	"kontor/internal/model"
)

// A folder counts under the topmost folder that holds no album: a whole
// artist of leftovers once, loose files at the root not at all, and
// nothing where a file may be music.
func TestLeftovers(t *testing.T) {
	files := func(names ...string) []model.File {
		var out []model.File
		for _, name := range names {
			out = append(out, model.File{Name: name})
		}
		return out
	}
	bare := map[string][]model.File{
		".": files("a.txt"), "Ann": files("artist.jpg"), "Ann/Fog/Scans": files("a.jpg", "b.jpg"),
		"Ann/Old": files("01.lrc", "cover.jpg"), "Ann/Old/Scans": files("c.PNG"),
		"Bob/Old": files("01.lrc", "02.lrc", ".directory"), "Bob/New/Lyrics": files("01.elrc"),
		"Cy/SACD": files("01.dsf"), "Cy/Mix/Lyrics": files("01.lrc"), "Cy/Mix": files("01.mka"),
	}
	want := map[string]int{"Ann/Old": 3, "Bob": 4}
	if got := Leftovers([]string{"Ann/Fog"}, bare); !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

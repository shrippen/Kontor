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
		"Bob/Old": files("01.lrc", "02.lrc", ".directory", "03.srt", "04.ttml", "05.yaml"), "Bob/New/Lyrics": files("01.elrc"),
		"Cy/SACD": files("01.dsf"), "Cy/Mix/Lyrics": files("01.lrc"), "Cy/Mix": files("01.mka"),
		"Zed": files("cover.jpg"), "Zed/.Hidden": nil, // a hidden folder may hold music
	}
	want := map[string]int{"Ann/Old": 3, "Bob": 7}
	if got := Leftovers([]string{"Ann/Fog"}, bare); !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// An album that came in after the scan (an import) is no leftover, nor is
// the folder above it.
func TestBareSkipsAlbums(t *testing.T) {
	rest := map[string]int{"Bob": 1, "Ann/Old": 2}
	hints := Bare(rest, []string{"Bob/New", "Ann/Fog"})
	if len(hints) != 1 || hints[0].Card.Folder != "Ann/Old" || hints[0].Files != 2 {
		t.Errorf("%+v, want only Ann/Old with 2 files", hints)
	}
}

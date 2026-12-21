package checks

import (
	"maps"
	"testing"

	"kontor/internal/model"
)

func files(names ...string) []model.File {
	out := make([]model.File, len(names))
	for i, name := range names {
		out[i] = model.File{Name: name}
	}
	return out
}

// Lyrics left in "Soundtracks/[1962] Dr. No" belong to the album of that
// name elsewhere, track by disc and number; a name two albums share, or a
// lyric no track fits, is no proposal.
func TestStrays(t *testing.T) {
	albums := map[string][]model.File{
		"John Barry/[1962] Dr. No": files("01.01 - Theme.mp3", "01.01 - Theme.txt", "01.02 - Calypso.mp3", "01.02 - Calypso.lrc"),
		"Ann/Twice":                files("01.01 - A.flac"),
		"Bo/Twice":                 files("01.01 - A.flac"),
		"Cy/Fog":                   files("01.01 - A.flac"),
	}
	bare := map[string][]model.File{
		"Soundtracks/[1962] Dr. No":       files("01.01  John Barry - Theme.lrc", "01.01  John Barry - Theme.txt", "cover.jpg"),
		"Soundtracks/[1962] Dr. No/Extra": files("01.02  Byron Lee - Calypso.lrc", "02.09 Gone.lrc"),
		"Soundtracks/Twice":               files("01.01 A.lrc"),
		"Soundtracks/Fog":                 files("cover.jpg"),
	}
	rest := map[string]int{"Soundtracks/[1962] Dr. No": 5, "Soundtracks/Twice": 1, "Soundtracks/Fog": 1}

	got := Strays(rest, albums, bare)
	want := map[string]model.Stray{"Soundtracks/[1962] Dr. No": {Album: "John Barry/[1962] Dr. No", Lyrics: 2, Taken: 1}}
	if !maps.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

package checks

import (
	"testing"

	"kontor/internal/model"
)

func TestPlains(t *testing.T) {
	files := func(names ...string) []model.File {
		out := make([]model.File, 0, len(names))
		for _, n := range names {
			out = append(out, model.File{Name: n})
		}
		return out
	}
	albums := map[string][]model.File{
		// Fog: 01 only .txt, 02 .txt and .lrc, 04 .txt and .elrc (which
		// Navidrome prefers too). 03's .txt lost its track's name: maybe
		// its only lyrics, so never spare. notes.txt is no lyric.
		"Ann/Fog": files("01.01 - A.flac", "01.01 - A.txt", "01.02 - B.flac", "01.02 - B.txt", "01.02 - B.lrc",
			"01.03 - Fog (Live).flac", "01.03 - Fog.txt", "01.04 - D.flac", "01.04 - D.elrc", "01.04 - D.txt",
			"notes.txt", "cover.jpg"),
		// Navidrome matches names regardless of case: b.lrc hides B.txt.
		"Ann/Ice": files("01.02 - B.flac", "01.02 - B.txt", "01.02 - b.lrc", "01.03 - C.flac", "01.03 - c.txt"),
		"Ann/Sea": files("01.01 - A.flac", "01.01 - A.lrc", "info.txt"),
	}

	got := Plains(albums)
	if want := (model.Plain{Convert: 1, Spare: 2}); got["Ann/Fog"] != want {
		t.Errorf("Fog: got %+v, want %+v", got["Ann/Fog"], want)
	}
	if want := (model.Plain{Convert: 1, Spare: 1}); got["Ann/Ice"] != want {
		t.Errorf("Ice: got %+v, want %+v", got["Ann/Ice"], want)
	}
	if _, ok := got["Ann/Sea"]; ok {
		t.Error("Sea has no plain lyrics, yet is listed")
	}

	cards := []model.Card{{Folder: "Ann/Fog"}, {Folder: "Ann/Sea"}}
	hints := PlainHints(got, cards)
	if len(hints) != 1 || hints[0].Kind != model.HintPlain || hints[0].Plain.Convert != 1 {
		t.Errorf("hints %+v", hints)
	}
}

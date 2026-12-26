package match

import (
	"slices"
	"testing"

	"kontor/internal/model"
)

// An album takes its tracks, their lyrics and its own subfolders; the rest
// is noted as staying.
func TestParts(t *testing.T) {
	at := func(name string, tags ...string) model.Track {
		track := tagged(tags...)
		track.Place = model.Place{Root: model.RootInbox, Rel: "preview/x/" + name}
		return track
	}
	tracks := []model.Track{
		at("01.flac", model.TagAlbum, "Fog"),
		at("02.flac", model.TagAlbum, "Sea"),
		at("03.flac"),
		at("CD/04.flac", model.TagAlbum, "Sea"),
		at("Both/05.flac", model.TagAlbum, "Fog"),
		at("Both/06.flac", model.TagAlbum, "Sea"),
		at("Half/07.flac", model.TagAlbum, "Fog"),
		at("Half/08.flac"),
	}
	names := []string{
		"01.flac", "01.lrc", "01.txt", "02.elrc", "02.flac", "02.srt", "02.ttml", "02.yaml", "03.flac", "03.lrc", "cover.jpg",
		"Both/05.flac", "Both/06.flac", "Both/back.jpg", "CD/04.flac", "CD/Scans/a.jpg", "CD/notes.txt",
		"Half/07.flac", "Half/08.flac", "Half/b.jpg", "Scans/c.jpg",
	}

	stays := []string{"03.flac", "03.lrc", "cover.jpg", "Both/back.jpg", "Half/08.flac", "Half/b.jpg", "Scans/c.jpg"}
	want := []model.Group{
		{Name: "Fog", Tracks: 3, Files: model.JoinNames([]string{"01.flac", "01.lrc", "01.txt", "Both/05.flac", "Half/07.flac"}), Stays: model.JoinNames(stays)},
		{Name: "Sea", Tracks: 3, Files: model.JoinNames([]string{"02.elrc", "02.flac", "02.srt", "02.ttml", "02.yaml", "Both/06.flac", "CD/04.flac", "CD/Scans/a.jpg", "CD/notes.txt"})},
	}
	if got := Parts("preview/x", tracks, names); !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := Parts("preview/x", tracks[:1], names[:1]); len(got) != 1 || got[0].Files != "" {
		t.Errorf("one album: %+v", got)
	}
}

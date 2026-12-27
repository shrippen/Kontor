package checks

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

var (
	mp3Audio   = model.Audio{Codec: "mpeg", Bitrate: 192, SampleRate: 44100}
	flacAudio  = model.Audio{Codec: "flac", SampleRate: 44100, BitDepth: 16}
	wholeSound = model.Cutoff{Hz: 21800, Drop: 80, Rest: -80}
)

func titled(title string, audio model.Audio, seconds int) model.Track {
	return model.Track{Audio: audio, Length: time.Duration(seconds) * time.Second,
		Tags: model.Tags{model.TagTitle: {title}, model.TagArtist: {"Ann - Bo"}, model.TagTrack: {"2"}}}
}

// untitled is a file without tags.
func untitled(name, problem string, seconds int) model.Track {
	return model.Track{Audio: mp3Audio, Length: time.Duration(seconds) * time.Second, Problem: problem,
		Place: model.Place{Rel: "Ann/Fog/" + name}}
}

func measured(tracks ...model.Track) model.AlbumCopy {
	return model.AlbumCopy{Tracks: tracks, Cuts: slices.Repeat([]model.Cutoff{wholeSound}, len(tracks))}
}

// A guest without brackets, or with a dash in them, may hide a version: the
// titles are paired, but never silently (Z-12).
func TestShortfallsGuests(t *testing.T) {
	for _, title := range []string{
		"Fog feat. Bo – Live", "Fog feat. Bo Remix", "Fog feat. Bo, Live", "Fog feat. Bo: Live", "Fog (feat. Bo - Live)",
		"Fog [ft. Bo — Live]",
	} {
		old, next := measured(titled(title, mp3Audio, 200)), measured(titled("Fog", flacAudio, 200))
		want := []model.Doubt{{Kind: model.DoubtOther, Name: title}}
		if got := Shortfalls(old, next); !slices.Equal(got, want) {
			t.Errorf("%s: %+v, want %+v", title, got, want)
		}
	}

	// The same title is paired first, and needs no word.
	old := measured(titled("Fog feat. Bo Remix", mp3Audio, 200), titled("Fog", mp3Audio, 200))
	next := measured(titled("Fog", flacAudio, 200), titled("Fog feat. Bo Remix", flacAudio, 200))
	if got := Shortfalls(old, next); len(got) != 0 {
		t.Errorf("same titles: %+v", got)
	}
	// A dash before the version still finds it.
	old, next = measured(titled("Fog feat. Bo - Live", mp3Audio, 200)), measured(titled("Fog - Live", flacAudio, 200))
	want := []model.Doubt{{Kind: model.DoubtOther, Name: "Fog feat. Bo - Live"}}
	if got := Shortfalls(old, next); !slices.Equal(got, want) {
		t.Errorf("version: %+v, want %+v", got, want)
	}
}

// File names are compared without accents and behind the whole artist; a
// whole file without a title is found by its name too, if about as long.
func TestShortfallsFiles(t *testing.T) {
	for file, title := range map[string]string{
		"02 - Grosse.mp3": "Größe", "02 - Ole.mp3": "Øle", "02 - Cafe.mp3": "Café", "02 Ann - Bo - Fog.mp3": "Fog",
	} {
		for _, problem := range []string{"cut", ""} {
			old, next := measured(untitled(file, problem, 200)), measured(titled(title, flacAudio, 200))
			if got := Shortfalls(old, next); len(got) != 0 {
				t.Errorf("%s %q: %+v", file, problem, got)
			}
		}
	}

	old, next := measured(untitled("02 - Fog.mp3", "", 100)), measured(titled("Fog", flacAudio, 200))
	want := []model.Doubt{{Kind: model.DoubtLost, Name: "02 - Fog.mp3"}, {Kind: model.DoubtSame}}
	if got := Shortfalls(old, next); !slices.Equal(got, want) {
		t.Errorf("other length: %+v, want %+v", got, want)
	}
}

// A short or silent piece casts no doubt while other files were measured.
func TestShortfallsQuiet(t *testing.T) {
	old := measured(titled("A", mp3Audio, 200))
	next := measured(titled("A", flacAudio, 200), titled("Hush", flacAudio, 3))
	next.Cuts[1], next.Quiet = model.Cutoff{}, []bool{false, true}
	if got := Shortfalls(old, next); len(got) != 0 {
		t.Errorf("one quiet: %+v", got)
	}

	next.Cuts[0], next.Quiet = model.Cutoff{}, []bool{true, true}
	want := []model.Doubt{{Kind: model.DoubtUnmeasured, Name: "A, Hush"}}
	if got := Shortfalls(old, next); !slices.Equal(got, want) {
		t.Errorf("all quiet: %+v, want %+v", got, want)
	}
}

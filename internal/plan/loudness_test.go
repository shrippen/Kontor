package plan

import (
	"maps"
	"math"
	"slices"
	"testing"

	"kontor/internal/model"
)

func track(name, codec string, tags model.Tags) model.Track {
	return model.Track{Place: model.Place{Rel: name}, Audio: model.Audio{Codec: codec}, Tags: tags}
}

func same(a, b model.Tags) bool { return maps.EqualFunc(a, b, slices.Equal) }

// The album is weighed by the blocks, not the mean of the tracks: nine
// blocks at -10 and one at -30 are -10.45, not -20. Silence weighs nothing,
// the peak is the highest.
func TestAlbumLoudness(t *testing.T) {
	got, ok := albumLoudness([]model.Loudness{{LUFS: -10, Blocks: 9, Peak: 0.5}, {LUFS: -30, Blocks: 1, Peak: 0.9}, {LUFS: -70}})
	if !ok || math.Abs(got.LUFS+10.4532) > 0.001 || got.Peak != 0.9 || got.Blocks != 10 {
		t.Errorf("%+v %v", got, ok)
	}
	for _, none := range [][]model.Loudness{{{LUFS: -70}}, {{LUFS: -10, Blocks: 1}, {Unknown: true}}} {
		if got, ok := albumLoudness(none); ok {
			t.Errorf("%+v: %+v", none, got)
		}
	}
}

func TestLoudness(t *testing.T) {
	old := model.Tags{"TITLE": {"x"}, "REPLAYGAIN_REFERENCE_LOUDNESS": {"89"}, "R128_TRACK_GAIN": {"1"}}
	tracks := []model.Track{
		track("a.flac", "flac", old),
		track("b.opus", "opus", model.Tags{"REPLAYGAIN_TRACK_GAIN": {"1 dB"}}),
		track("c.flac", "flac", old), // silent
		track("d.ape", "ape", old),
		track("e.wma", "wmav2", old),
	}
	one := model.Loudness{LUFS: -8.54, Peak: 0.90208, Blocks: 1}
	got := Loudness(tracks, []model.Loudness{one, one, {LUFS: -70}, one, one}, -18, AlbumGains)

	want := model.Tags{
		"REPLAYGAIN_TRACK_GAIN": {"-9.46 dB"}, "REPLAYGAIN_TRACK_PEAK": {"0.902080"},
		"REPLAYGAIN_ALBUM_GAIN": {"-9.46 dB"}, "REPLAYGAIN_ALBUM_PEAK": {"0.902080"},
		"REPLAYGAIN_REFERENCE_LOUDNESS": nil, "R128_TRACK_GAIN": nil,
	}
	if !same(got[0], want) {
		t.Errorf("flac: %v", got[0])
	}
	// -23 - -8.54 = -14.46 dB, times 256
	opus := model.Tags{"R128_TRACK_GAIN": {"-3702"}, "R128_ALBUM_GAIN": {"-3702"}, "REPLAYGAIN_TRACK_GAIN": nil}
	if !same(got[1], opus) {
		t.Errorf("opus: %v", got[1])
	}
	for i := 2; i < len(got); i++ {
		if got[i] != nil {
			t.Errorf("%s: %v", tracks[i].Place.Rel, got[i])
		}
	}
}

// A track that does not decode is left alone, and no track of the album gets album values.
func TestLoudnessUnknown(t *testing.T) {
	got := Loudness([]model.Track{track("a.flac", "flac", nil), track("b.flac", "flac", nil)},
		[]model.Loudness{{LUFS: -18, Peak: 1, Blocks: 1}, {Unknown: true}}, -18, AlbumGains)
	if !same(got[0], model.Tags{"REPLAYGAIN_TRACK_GAIN": {"0.00 dB"}, "REPLAYGAIN_TRACK_PEAK": {"1.000000"}}) || got[1] != nil {
		t.Errorf("%v", got)
	}
}

// A part of an album gets no values of the album; those its file brought
// are removed (E-10).
func TestLoudnessTrackGains(t *testing.T) {
	old := model.Tags{"REPLAYGAIN_ALBUM_GAIN": {"1 dB"}}
	got := Loudness([]model.Track{track("a.flac", "flac", old)}, []model.Loudness{{LUFS: -18, Peak: 1, Blocks: 1}}, -18, TrackGains)
	want := model.Tags{"REPLAYGAIN_TRACK_GAIN": {"0.00 dB"}, "REPLAYGAIN_TRACK_PEAK": {"1.000000"}, "REPLAYGAIN_ALBUM_GAIN": nil}
	if !same(got[0], want) {
		t.Errorf("%v", got[0])
	}
}

// An album not known whole keeps its values; only the tracks get theirs.
func TestLoudnessKeepAlbum(t *testing.T) {
	old := model.Tags{"REPLAYGAIN_ALBUM_GAIN": {"1 dB"}, "R128_ALBUM_GAIN": {"1"}}
	one := model.Loudness{LUFS: -18, Peak: 1, Blocks: 1}
	got := Loudness([]model.Track{track("a.flac", "flac", old), track("b.opus", "opus", old)}, []model.Loudness{one, one}, -18, KeepAlbum)
	flac := model.Tags{"REPLAYGAIN_TRACK_GAIN": {"0.00 dB"}, "REPLAYGAIN_TRACK_PEAK": {"1.000000"}, "R128_ALBUM_GAIN": nil}
	opus := model.Tags{"R128_TRACK_GAIN": {"-1280"}, "REPLAYGAIN_ALBUM_GAIN": nil}
	if !same(got[0], flac) || !same(got[1], opus) {
		t.Errorf("%v %v", got[0], got[1])
	}
}

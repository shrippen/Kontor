package checks

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

// A copy is better if every title is in it, none worse and one better (Z-11).
func TestShortfalls(t *testing.T) {
	mp3 := model.Audio{Codec: "mpeg", Bitrate: 192, SampleRate: 44100}
	flac := model.Audio{Codec: "flac", SampleRate: 44100, BitDepth: 16}
	track := func(title, recording string, audio model.Audio, seconds int) model.Track {
		return model.Track{Audio: audio, Length: time.Duration(seconds) * time.Second,
			Tags: model.Tags{model.TagTitle: {title}, model.TagRecordingID: {recording}}}
	}
	// Lossless files were measured and are whole, unless said.
	whole := []model.Cutoff{{Hz: 21800, Drop: 80, Rest: -80}}
	cut := []model.Cutoff{{Hz: 16000, Drop: 80, Rest: -80}}
	one := func(tracks ...model.Track) model.AlbumCopy { return model.AlbumCopy{Tracks: tracks, Cuts: whole} }
	with := func(cuts []model.Cutoff, tracks ...model.Track) model.AlbumCopy {
		return model.AlbumCopy{Tracks: tracks, Cuts: cuts}
	}
	fake := model.Doubt{Kind: model.DoubtFake}
	lost := model.Doubt{Kind: model.DoubtLost, Name: "A"}
	same := model.Doubt{Kind: model.DoubtSame}

	for name, c := range map[string]struct {
		old, next model.AlbumCopy
		want      []model.Doubt
	}{
		"better":            {one(track("A", "", mp3, 200)), one(track("a", "", flac, 203), track("B", "", flac, 100)), nil},
		"by recording":      {one(track("A", "r", mp3, 200)), one(track("Other", "r", flac, 200)), nil},
		"other length":      {one(track("A", "", mp3, 200)), one(track("A", "", flac, 100)), []model.Doubt{lost, same}},
		"length unknown":    {one(track("A", "", mp3, 0)), one(track("A", "", flac, 100)), []model.Doubt{lost, same}},
		"one file for two":  {one(track("A", "", mp3, 200), track("A", "", mp3, 200)), one(track("A", "", flac, 200)), []model.Doubt{lost}},
		"no title":          {one(track("", "", mp3, 200)), one(track("", "", flac, 200)), []model.Doubt{{Kind: model.DoubtLost, Name: "."}, same}},
		"as good":           {one(track("A", "", mp3, 200)), one(track("A", "", mp3, 200)), []model.Doubt{same}},
		"worse":             {one(track("A", "", flac, 200)), one(track("A", "", mp3, 200)), []model.Doubt{{Kind: model.DoubtWorse, Name: "A"}}},
		"more bits":         {one(track("A", "", flac, 200)), one(track("A", "", model.Audio{Codec: "flac", SampleRate: 96000, BitDepth: 24}, 200)), nil},
		"for a fake":        {with(cut, track("A", "", flac, 200)), one(track("A", "", flac, 200)), nil},
		"a fake for a fake": {with(cut, track("A", "", flac, 200)), with(cut, track("A", "", flac, 200)), []model.Doubt{same, fake}},
		"not measured":      {one(track("A", "", mp3, 200)), with(nil, track("A", "", flac, 200)), []model.Doubt{{Kind: model.DoubtUnmeasured}}},
	} {
		if got := Shortfalls(c.old, c.next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

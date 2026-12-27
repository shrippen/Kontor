package checks

import (
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
)

// A copy is better if every title is in it, none worse and one better (Z-12).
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
	fake := model.Doubt{Kind: model.DoubtFake, Name: "A"}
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

// Damage of the old album, other recordings, guests in a title and single
// suspect files (Z-12).
func TestShortfallsCloser(t *testing.T) {
	mp3 := model.Audio{Codec: "mpeg", Bitrate: 192, SampleRate: 44100}
	flac := model.Audio{Codec: "flac", SampleRate: 44100, BitDepth: 16}
	track := func(title, recording string, audio model.Audio, seconds int) model.Track {
		return model.Track{Audio: audio, Length: time.Duration(seconds) * time.Second,
			Tags: model.Tags{model.TagTitle: {title}, model.TagRecordingID: {recording}}}
	}
	spoiled := func(t model.Track) model.Track { t.Problem = "cut"; return t }
	unread := func(name string) model.Track {
		return model.Track{Problem: "read tags", Place: model.Place{Rel: "Ann/Fog/" + name}}
	}
	numbered := func(n string, t model.Track) model.Track { t.Tags[model.TagTrack] = []string{n}; return t }
	whole := model.Cutoff{Hz: 21800, Drop: 80, Rest: -80}
	cut := model.Cutoff{Hz: 16000, Drop: 80, Rest: -80}
	one := func(tracks ...model.Track) model.AlbumCopy {
		return model.AlbumCopy{Tracks: tracks, Cuts: []model.Cutoff{whole, whole, whole}}
	}
	same := model.Doubt{Kind: model.DoubtSame}

	for name, c := range map[string]struct {
		old, next model.AlbumCopy
		want      []model.Doubt
	}{
		"whole for damaged":         {one(spoiled(track("A", "", flac, 50))), one(track("A", "", flac, 200)), nil},
		"unread, by name":           {one(unread("01 - A.mp3")), one(track("A", "", flac, 200)), nil},
		"unread, by number":         {one(unread("02.mp3")), one(numbered("2", track("A", "", flac, 200))), nil},
		"unread, by Track n":        {one(unread("Track 02.mp3")), one(numbered("2", track("A", "", flac, 200))), nil},
		"unread, two of the number": {one(unread("02.mp3")), one(numbered("2", track("A", "", flac, 200)), numbered("2", track("B", "", flac, 200))), []model.Doubt{{Kind: model.DoubtUnread, Name: "02.mp3"}, same}},
		"unread, not found":         {one(unread("02 Other.mp3")), one(numbered("2", track("A", "", flac, 200))), []model.Doubt{{Kind: model.DoubtUnread, Name: "02 Other.mp3"}, same}},
		"other recording":           {one(track("A", "r", mp3, 200)), one(track("A", "s", flac, 200)), []model.Doubt{{Kind: model.DoubtOther, Name: "A"}}},
		"a guest in the title":      {one(track("A (feat. Bo)", "", mp3, 200), track("B", "", mp3, 200)), one(track("A", "", flac, 200), track("B ft. Cy", "", flac, 200)), nil},
		"one file looks lossy": {one(track("A", "", mp3, 200), track("B", "", mp3, 200), track("C", "", mp3, 200)),
			model.AlbumCopy{Tracks: []model.Track{track("A", "", flac, 200), track("B", "", flac, 200), track("C", "", flac, 200)}, Cuts: []model.Cutoff{whole, cut, whole}},
			[]model.Doubt{{Kind: model.DoubtFake, Name: "B"}}},
	} {
		if got := Shortfalls(c.old, c.next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

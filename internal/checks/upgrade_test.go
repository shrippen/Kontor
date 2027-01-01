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
	one := func(tracks ...model.Track) model.AlbumCopy {
		return model.AlbumCopy{Tracks: tracks, Cuts: slices.Repeat(whole, len(tracks))}
	}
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
		"not measured":      {one(track("A", "", mp3, 200)), with(nil, track("A", "", flac, 200)), []model.Doubt{{Kind: model.DoubtUnmeasured, Name: "A"}}},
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
		"whole for frayed":          {model.AlbumCopy{Tracks: []model.Track{track("A", "", flac, 200)}, Frayed: []bool{true}}, one(track("A", "", flac, 200)), nil},
		"unread, by name":           {one(unread("01 - A.mp3")), one(track("A", "", flac, 200)), nil},
		"unread, by number":         {one(unread("02.mp3")), one(numbered("2", track("A", "", flac, 200))), nil},
		"unread, by Track n":        {one(unread("Track 02.mp3")), one(numbered("2", track("A", "", flac, 200))), nil},
		"unread, two of the number": {one(unread("02.mp3")), one(numbered("2", track("A", "", flac, 200)), numbered("2", track("B", "", flac, 200))), []model.Doubt{{Kind: model.DoubtUnread, Name: "02.mp3"}, same}},
		"unread, not found":         {one(unread("02 Other.mp3")), one(numbered("2", track("A", "", flac, 200))), []model.Doubt{{Kind: model.DoubtUnread, Name: "02 Other.mp3"}, same}},
		"other recording":           {one(track("A", "r", mp3, 200)), one(track("A", "s", flac, 200)), []model.Doubt{{Kind: model.DoubtOther, Name: "A"}}},
		"a guest in the title":      {one(track("A (feat. Bo)", "", mp3, 200), track("B", "", mp3, 200)), one(track("A", "", flac, 200), track("B ft. Cy", "", flac, 200)), []model.Doubt{{Kind: model.DoubtOther, Name: "B"}}},
		"one file looks lossy": {one(track("A", "", mp3, 200), track("B", "", mp3, 200), track("C", "", mp3, 200)),
			model.AlbumCopy{Tracks: []model.Track{track("A", "", flac, 200), track("B", "", flac, 200), track("C", "", flac, 200)}, Cuts: []model.Cutoff{whole, cut, whole}},
			[]model.Doubt{{Kind: model.DoubtFake, Name: "B"}}},
	} {
		if got := Shortfalls(c.old, c.next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// A file without tags is found by a name the example rules write; a healthy
// track is paired before a spoiled one; unmeasured files are named (Z-12).
func TestShortfallsNames(t *testing.T) {
	flac := model.Audio{Codec: "flac", SampleRate: 44100, BitDepth: 16}
	mp3 := model.Audio{Codec: "mpeg", Bitrate: 192, SampleRate: 44100}
	track := func(title, disc, number string, audio model.Audio, seconds int) model.Track {
		return model.Track{Audio: audio, Length: time.Duration(seconds) * time.Second,
			Tags: model.Tags{model.TagTitle: {title}, model.TagArtist: {"AC/DC"}, model.TagDisc: {disc}, model.TagTrack: {number}}}
	}
	unread := func(name string) model.AlbumCopy {
		return model.AlbumCopy{Tracks: []model.Track{{Problem: "read tags", Place: model.Place{Rel: "Ann/Fog/" + name}}}}
	}
	whole := model.Cutoff{Hz: 21800, Drop: 80, Rest: -80}
	discs := model.AlbumCopy{Cuts: []model.Cutoff{whole, whole},
		Tracks: []model.Track{track("Fog", "1", "2", flac, 200), track("Sea", "2", "2", flac, 200)}}

	for _, name := range []string{
		"1.02 - Fog.mp3", "1-02 Fog.mp3", "1.02 AC_DC - Fog.mp3", "1.02 Fog.mp3", "1.02.mp3", "2.02.mp3",
	} {
		if got := Shortfalls(unread(name), discs); len(got) != 0 {
			t.Errorf("%s: %+v, want none", name, got)
		}
	}
	lacks := []model.Doubt{{Kind: model.DoubtUnread, Name: "3.02.mp3"}, {Kind: model.DoubtSame}}
	if got := Shortfalls(unread("3.02.mp3"), discs); !slices.Equal(got, lacks) {
		t.Errorf("another disc: %+v, want %+v", got, lacks)
	}

	spoiled := track("Fog", "1", "1", mp3, 50)
	spoiled.Problem = "cut"
	twice := model.AlbumCopy{Tracks: []model.Track{spoiled, track("FOG", "1", "2", mp3, 200)}}
	once := model.AlbumCopy{Tracks: []model.Track{track("Fog", "1", "2", flac, 200)}, Cuts: []model.Cutoff{whole}}
	if got, want := Shortfalls(twice, once), []model.Doubt{{Kind: model.DoubtLost, Name: "Fog"}}; !slices.Equal(got, want) {
		t.Errorf("healthy first: %+v, want %+v", got, want)
	}

	some := model.AlbumCopy{Cuts: []model.Cutoff{whole, {}, {}},
		Tracks: []model.Track{track("A", "1", "1", flac, 200), track("B", "1", "2", flac, 200), track("C", "1", "3", flac, 200)}}
	old := model.AlbumCopy{Tracks: []model.Track{track("A", "1", "1", mp3, 200)}}
	if got, want := Shortfalls(old, some), []model.Doubt{{Kind: model.DoubtUnmeasured, Name: "B, C"}}; !slices.Equal(got, want) {
		t.Errorf("unmeasured: %+v, want %+v", got, want)
	}
}

// What a guest in a title may hide is asked about; the same guest written
// another way is not (Z-12).
func TestShortfallsHidden(t *testing.T) {
	album := func(codec, title string) model.AlbumCopy {
		return model.AlbumCopy{Cuts: []model.Cutoff{{Hz: 21800, Drop: 80, Rest: -80}}, Tracks: []model.Track{{
			Audio: model.Audio{Codec: codec, Bitrate: 192, SampleRate: 44100}, Length: 200 * time.Second,
			Tags: model.Tags{model.TagTitle: {title}}}}}
	}
	for _, c := range []struct {
		old, next string
		asks      bool
	}{
		{"Fog (feat. Bo)", "Fog", false},
		{"Fog feat. Bo", "Fog (ft. Bo)", false},
		{"Fog feat. Bo Remix", "Fog", true},
		{"Fog (feat. Bo—Live)", "Fog", true},
		{"Fog (feat. Bo–Live)", "Fog", true},
		{"Fog (feat. Jay-Z)", "Fog", false},
		{"Fog (feat. Bo [Live])", "Fog", true},
		{"Fog (feat. Bo)", "Fog (feat. Cy)", true},
	} {
		if got := Shortfalls(album("mpeg", c.old), album("flac", c.next)); (len(got) > 0) != c.asks {
			t.Errorf("%q, %q: %+v, want a doubt: %v", c.old, c.next, got, c.asks)
		}
	}
}

// Quiet pieces go unsaid only while most of the album was measured.
func TestShortfallsMostQuiet(t *testing.T) {
	for quiet, want := range map[int]int{1: 0, 2: 0, 3: 1} {
		next := model.AlbumCopy{}
		for i := range 4 {
			next.Tracks = append(next.Tracks, model.Track{Audio: model.Audio{Codec: "flac"}})
			next.Quiet = append(next.Quiet, i < quiet)
			next.Cuts = append(next.Cuts, model.Cutoff{})
			if i >= quiet {
				next.Cuts[i] = model.Cutoff{Hz: 21800, Drop: 80, Rest: -80}
			}
		}
		if got := unsound(next); len(got) != want {
			t.Errorf("%d of 4 quiet: %+v, want %d", quiet, got, want)
		}
	}
}

// A file without a title is the one of two with the guest its name tells.
func TestShortfallsNamedGuest(t *testing.T) {
	var next model.AlbumCopy
	for _, title := range []string{"Fog (feat. Cy)", "Fog (feat. Bo)"} {
		next.Tracks = append(next.Tracks, model.Track{Tags: model.Tags{model.TagTitle: {title}}})
	}
	for _, name := range []string{"02 - Fog (feat. Bo)", "02 - Fog feat. Bo"} {
		old := model.Track{Problem: "read tags", Place: model.Place{Rel: "Ann/Sea/" + name + ".mp3"}}
		if got := pairUp([]model.Track{old}, next.Tracks); got[0] != 1 {
			t.Errorf("%s: %v, want 1", name, got)
		}
	}
}

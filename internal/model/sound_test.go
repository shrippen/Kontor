package model

import (
	"testing"
	"time"
)

func TestSoundOf(t *testing.T) {
	flac := func(rate, depth int) Track {
		return Track{Length: time.Minute, Audio: Audio{Codec: "flac", SampleRate: rate, BitDepth: depth}}
	}
	mp3 := Track{Length: time.Minute, Audio: Audio{Codec: "mpeg", SampleRate: 44100, Bitrate: 192}}
	broken := Track{Length: time.Minute, Problem: "unreadable"}

	for _, c := range []struct {
		name   string
		tracks []Track
		want   Sound
	}{
		{"none", nil, Sound{Expected: 9}},
		{"lossless", []Track{flac(44100, 16), flac(96000, 24)},
			Sound{Tracks: 2, Expected: 9, Codec: "flac", SampleRate: 96000, BitDepth: 24, Length: 2 * time.Minute}},
		{"mixed and broken", []Track{flac(44100, 16), mp3, broken},
			Sound{Tracks: 3, Expected: 9, Codec: codecMixed, SampleRate: 44100, BitDepth: 16, Bitrate: 96, Length: 3 * time.Minute}},
	} {
		if got := SoundOf(c.tracks, 9); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

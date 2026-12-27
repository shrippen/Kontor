package checks

import (
	"reflect"
	"testing"
)

// release makes songs of these sounds in one codec.
func release(codec string, bitrate int, sounds ...int) Release {
	var out Release
	for _, sound := range sounds {
		out.Songs = append(out.Songs, Song{Sound: sound, Codec: codec, Bitrate: bitrate, Rate: 44100, Depth: 16})
	}
	return out
}

func TestSpares(t *testing.T) {
	flac := release("flac", 900, 1, 2)
	mp3 := release("mp3", 320, 1, 2)
	low := release("mp3", 128, 1, 2)
	hires := release("flac", 2000, 1, 2)
	for i := range hires.Songs {
		hires.Songs[i].Depth, hires.Songs[i].Rate = 24, 96000
	}
	fast := release("flac", 1500, 1, 2)
	for i := range fast.Songs {
		fast.Songs[i].Rate = 48000
	}
	part := release("flac", 900, 1, 2)
	part.Expected = 3
	hiresMore := release("flac", 2000, 1, 2, 3)
	for i := range hiresMore.Songs {
		hiresMore.Songs[i].Depth, hiresMore.Songs[i].Rate = 24, 96000
	}
	sampler := release("flac", 900, 1, 2)
	sampler.Compilation = true

	for name, c := range map[string]struct {
		in   []Release
		want []Spare
	}{
		"lossless":             {[]Release{mp3, flac}, []Spare{{0, 1, ByLossless, true}}},
		"bitrate":              {[]Release{low, mp3}, []Spare{{0, 1, ByBitrate, true}}},
		"depth":                {[]Release{flac, hires}, []Spare{{0, 1, ByDepth, true}}},
		"rate":                 {[]Release{fast, flac}, []Spare{{1, 0, ByRate, true}}},
		"studio":               {[]Release{sampler, flac}, []Spare{{0, 1, ByStudio, true}}},
		"complete":             {[]Release{part, mp3}, []Spare{{0, 1, ByWhole, true}}},
		"more":                 {[]Release{flac, release("flac", 900, 1, 2, 3)}, []Spare{{0, 1, ByMore, false}}},
		"the better larger":    {[]Release{hires, release("mp3", 128, 1, 2, 3), hiresMore}, []Spare{{0, 2, ByMore, false}, {1, 2, ByLossless, true}}},
		"quality beats studio": {[]Release{mp3, sampler}, []Spare{{0, 1, ByLossless, true}}},
		"owner":                {[]Release{flac, flac}, []Spare{{1, 0, ByOwner, true}}},
		"three alike": {[]Release{flac, flac, flac},
			[]Spare{{1, 0, ByOwner, true}, {2, 0, ByOwner, true}}},
		"three graded": {[]Release{low, flac, mp3},
			[]Spare{{0, 1, ByLossless, true}, {2, 1, ByLossless, true}}},
		"a title the other lacks": {[]Release{release("mp3", 128, 1, 2, 3), release("flac", 900, 1, 2, 4)}, nil},
		"an own title":            {[]Release{release("mp3", 128, 1, 0), flac}, nil},
		"one recording once only": {[]Release{release("mp3", 128, 1, 1), release("flac", 900, 1, 2)}, nil},
		"parts of two albums":     {[]Release{flac, release("flac", 900, 1), release("flac", 900, 2)}, []Spare{{1, 0, ByMore, false}, {2, 0, ByMore, false}}},
	} {
		if got, blocked := Spares(c.in); !reflect.DeepEqual(got, c.want) || blocked != nil {
			t.Errorf("%s: %v %v, want %v", name, got, blocked, c.want)
		}
	}
}

// What would be a twin but for a bar is told, and not proposed.
func TestSparesBarred(t *testing.T) {
	good := release("flac", 900, 1, 2)
	unheard := release("mp3", 128, 1, 2)
	unheard.Songs[1] = Song{Codec: "mp3", Unheard: BarUnread}
	more := release("flac", 900, 1, 2, 3)
	more.Songs[2] = Song{Codec: "flac", Unheard: BarNoPrint}
	box := release("flac", 900, 1, 2, 3)
	box.Compilation = true
	bootleg := good
	bootleg.Barred = BarBootleg

	for name, c := range map[string]struct {
		in   []Release
		want []Blocked
	}{
		"unread":             {[]Release{unheard, good}, []Blocked{{0, 1, BarUnread}}},
		"no print in larger": {[]Release{good, more}, []Blocked{{0, 1, BarNoPrint}}},
		"larger but lossy":   {[]Release{good, release("mp3", 320, 1, 2, 3)}, []Blocked{{0, 1, BarBetter}}},
		"album in a sampler": {[]Release{good, box}, []Blocked{{0, 1, BarStudio}}},
		"bootleg":            {[]Release{release("mp3", 128, 1, 2), bootleg}, []Blocked{{0, 1, BarBootleg}}},
	} {
		if spares, got := Spares(c.in); spares != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, spares, got, c.want)
		}
	}
}

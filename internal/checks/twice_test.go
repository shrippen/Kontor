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

func broken(r Release) Release {
	r.Damaged = true
	return r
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
	partLossy := release("mp3", 320, 1, 2)
	partLossy.Expected = 3
	mixed := release("flac", 900, 1, 2)
	mixed.Songs[1].Codec, mixed.Songs[1].Bitrate = "mp3", 128
	other := release("flac", 900, 1, 2)
	other.Songs[0].Codec, other.Songs[0].Bitrate = "mp3", 128

	for name, c := range map[string]struct {
		in   []Release
		want []Spare
	}{
		"lossless":             {[]Release{mp3, flac}, []Spare{{0, 1, ByLossless, true}}},
		"bitrate":              {[]Release{low, mp3}, []Spare{{0, 1, ByBitrate, true}}},
		"depth":                {[]Release{flac, hires}, []Spare{{0, 1, ByDepth, true}}},
		"rate":                 {[]Release{fast, flac}, []Spare{{1, 0, ByRate, true}}},
		"studio":               {[]Release{sampler, flac}, []Spare{{0, 1, ByStudio, true}}},
		"complete":             {[]Release{partLossy, mp3}, []Spare{{0, 1, ByWhole, true}}},
		"complete but lossy":   {[]Release{part, mp3}, []Spare{{1, 0, ByOwner, true}}},
		"a better title each":  {[]Release{mixed, other}, []Spare{{1, 0, ByOwner, true}}},
		"a few kbit more":      {[]Release{release("mp3", 140, 1, 2), low, release("mp3", 130, 1, 2, 3)}, []Spare{{0, 2, ByMore, false}, {1, 2, ByMore, false}}},
		"one title better":     {[]Release{mixed, release("mp3", 128, 1, 2)}, []Spare{{1, 0, ByLossless, true}}},
		"sound beats damage":   {[]Release{broken(flac), low}, []Spare{{0, 1, ByDamage, false}}},
		"sound beats studio":   {[]Release{broken(flac), sampler}, []Spare{{0, 1, ByDamage, false}}},
		"sound but larger":     {[]Release{broken(flac), release("mp3", 128, 1, 2, 3)}, []Spare{{0, 1, ByDamage, false}}},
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
	mixedGood := release("flac", 900, 1, 2)
	mixedGood.Songs[0].Codec, mixedGood.Songs[0].Bitrate = "mp3", 128
	mixedMore := release("flac", 900, 1, 2, 3)
	mixedMore.Songs[1].Codec, mixedMore.Songs[1].Bitrate = "mp3", 128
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
		"a better title":     {[]Release{mixedGood, mixedMore}, []Blocked{{0, 1, BarBetter}}},
		"much more bitrate":  {[]Release{release("mp3", 320, 1, 2), release("mp3", 128, 1, 2, 3)}, []Blocked{{0, 1, BarBetter}}},
		"larger is damaged":  {[]Release{good, broken(release("flac", 900, 1, 2, 3))}, []Blocked{{0, 1, BarDamaged}}},
		"both damaged":       {[]Release{broken(good), broken(good)}, []Blocked{{0, 1, BarDamaged}}},
		"bootleg":            {[]Release{release("mp3", 128, 1, 2), bootleg}, []Blocked{{0, 1, BarBootleg}}},
	} {
		if spares, got := Spares(c.in); spares != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, spares, got, c.want)
		}
	}
}

// A lossless release made from a lossy one does not beat a real lossy one by
// its format.
func TestSparesDoubted(t *testing.T) {
	fake, mp3 := release("flac", 900, 1, 2), release("mp3", 320, 1, 2)
	fake.Doubted = true
	for name, in := range map[string][]Release{"first": {fake, mp3}, "second": {mp3, fake}} {
		got, blocked := Spares(in)
		if want := []Spare{{1, 0, ByOwner, true}}; !reflect.DeepEqual(got, want) || blocked != nil {
			t.Error(name, got, blocked)
		}
	}
	// Against a real lossless one nothing changes, and more still wins.
	if got, _ := Spares([]Release{mp3, release("flac", 900, 1, 2)}); got[0].Why != ByLossless {
		t.Error(got)
	}
	more := release("flac", 900, 1, 2, 3)
	more.Doubted = true
	if got, _ := Spares([]Release{release("flac", 900, 1, 2), more}); len(got) != 1 || got[0].Why != ByMore {
		t.Error(got)
	}
}

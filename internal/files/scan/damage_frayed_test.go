package scan

import (
	"encoding/binary"
	"slices"
	"testing"

	"kontor/internal/model"
)

// Bytes behind the last frame that some program left, as found in real files.
var trailing = []byte{0xf0, 0x00, 0xff, 0x0f, 0x11, 0x22, 0x33, 0xff, 0x44, 0x55, 0x66, 0x77, 0x88, 0x0e, 0x55, 0xff, 0xf0}

// samplesAt is where the low bytes of STREAMINFO's total lie.
const samplesAt = 22

// flacTotal is the sample count of a FLAC plus by.
func flacTotal(data []byte, by int) []byte {
	out := slices.Clone(data)
	low := binary.BigEndian.Uint32(out[samplesAt:])
	binary.BigEndian.PutUint32(out[samplesAt:], low+uint32(by))
	return out
}

// All samples are there: what else a FLAC holds is no damage.
func TestCheckFLACExtra(t *testing.T) {
	flac := sample(t, "noise.flac")
	for name, data := range map[string][]byte{
		"bytes behind the last frame": slices.Concat(flac, trailing),
		"one sample more":             flacTotal(flac, -1),
	} {
		if got := checked(t, "a.flac", data); got != model.Whole {
			t.Errorf("%s: %q", name, got)
		}
	}

	// Bytes behind the sound do not excuse samples that lack, and many of them
	// are not what is left behind.
	if got := checked(t, "a.flac", slices.Concat(flacTotal(flac, 1), trailing)); got != model.Frayed {
		t.Errorf("a sample lacks: %q", got)
	}
	if got := checked(t, "a.flac", slices.Concat(flac, slices.Repeat(trailing, 6))); got == model.Whole {
		t.Errorf("100 bytes behind: %q", got)
	}
}

// Less than half a second lacks at the end of a FLAC.
func TestCheckFLACFrayed(t *testing.T) {
	flac := sample(t, "noise.flac")
	head := flacStarts(t, flac)
	last := head[len(head)-1]
	altered := slices.Clone(flac)
	altered[last+100] ^= 1

	// 16000 Hz, 1024 samples each: 6 frames are 0.38 s, 9 are 0.58 s.
	for name, c := range map[string]struct {
		data []byte
		want model.Damage
	}{
		"the last frame":         {flac[:last], model.Frayed},
		"half the last frame":    {flac[:last+500], model.Frayed},
		"six frames":             {flac[:head[len(head)-6]], model.Frayed},
		"nine frames":            {flac[:head[len(head)-9]], model.Cut},
		"half the file":          {flac[:len(flac)/2], model.Cut},
		"altered in the last":    {altered, model.Frayed},
		"a hole near the end":    {slices.Concat(flac[:head[len(head)-3]], flac[last:]), model.Holed},
		"altered before the end": {slices.Concat(altered[:head[3]+100], []byte{^flac[head[3]+100]}, flac[head[3]+101:]), model.Holed},
	} {
		if got := checked(t, "a.flac", c.data); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Without one whole frame nothing says that only the end lacks, however short
// the stream.
func TestCheckFLACNoFrame(t *testing.T) {
	flac := sample(t, "noise.flac")
	short := flacTotal(flac, 1024-16000)
	if got := checked(t, "a.flac", short[:flacStarts(t, flac)[0]+500]); got != model.Cut {
		t.Errorf("%q", got)
	}
}

// mp3Starts returns where the frames of an MP3 begin, the one that only says
// how many follow included.
func mp3Starts(t *testing.T, data []byte) (at []int) {
	t.Helper()
	start := firstFrame(data, 0, len(data))
	for start >= 0 && start < len(data) {
		long := mp3Frame(data[start:])
		if long == 0 {
			break
		}
		at = append(at, start)
		start += long
	}
	if len(at) < 30 {
		t.Fatalf("%d frames", len(at))
	}
	return at
}

// Fewer than 20 frames lack at the end of an MP3.
func TestCheckMP3Frayed(t *testing.T) {
	counted, plain := sample(t, "noise.mp3"), sample(t, "plain.mp3")
	at, free := mp3Starts(t, counted), mp3Starts(t, plain)
	n := len(at)

	for name, c := range map[string]struct {
		data []byte
		want model.Damage
	}{
		"part of the last frame": {counted[:len(counted)-10], model.Frayed},
		"five frames":            {counted[:at[n-5]], model.Frayed},
		"nineteen frames":        {counted[:at[n-19]], model.Frayed},
		"twenty frames":          {counted[:at[n-20]], model.Cut},
		"no count, part":         {plain[:free[len(free)-1]+10], model.Cut},
		"no count, a tenth":      {plain[:free[len(free)/10]+10], model.Cut},
		"no count, begun head":   {slices.Concat(plain, plain[free[0]:free[0]+2]), model.Cut},
	} {
		if got := checked(t, "a.mp3", c.data); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Some encoders end a stream with several pages marked as the last.
func TestCheckOggEnds(t *testing.T) {
	ogg := sample(t, "noise.ogg")
	again := func(number uint32) []byte {
		page := slices.Concat([]byte("OggS\x00\x04"), make([]byte, 8), ogg[14:18], make([]byte, 8), []byte{1, 1, 0})
		binary.LittleEndian.PutUint32(page[18:], number)
		binary.LittleEndian.PutUint32(page[22:], oggCRC(page))
		return page
	}
	next := lastPage(ogg) + 1

	if got := checked(t, "a.ogg", slices.Concat(ogg, again(next), again(next+1))); got != model.Whole {
		t.Errorf("two more last pages: %q", got)
	}
	if got := checked(t, "a.ogg", slices.Concat(ogg, again(next+5))); got != model.Holed {
		t.Errorf("pages lacking before one: %q", got)
	}
}

// lastPage is the number of the last page.
func lastPage(ogg []byte) uint32 {
	at := len(ogg) - 4
	for string(ogg[at:at+4]) != oggMark {
		at--
	}
	return binary.LittleEndian.Uint32(ogg[at+18:])
}

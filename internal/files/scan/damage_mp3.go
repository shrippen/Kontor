package scan

import (
	"bytes"
	"encoding/binary"
	"os"
	"time"

	"kontor/internal/model"
)

const (
	id3v1Size = 128
	// mp3Head is how many bytes say what a frame is.
	mp3Head = 4
	// startSlack is how much may lie before the first frame: padding that
	// some programs leave behind the tags.
	startSlack = 64 << 10
	// endSlack is how many zeros may lie behind the last frame of a file that
	// does not say how many it has.
	endSlack = 4 << 10
	// chained is how many frames in a row make sure they are frames.
	chained = 4
	// frayedFrames is from how many lacking frames on the end is missing, not
	// just the last moment: 20 are half a second.
	frayedFrames = 20
)

// withoutID3v1 takes the old tags from the end.
func withoutID3v1(data []byte) []byte {
	if n := len(data) - id3v1Size; n >= 0 && string(data[n:n+3]) == "TAG" {
		return data[:n]
	}
	return data
}

// checkMP3 walks from frame to frame. The first may be no sound but say how
// many follow ("Xing", "Info", or "VBRI"). untold: it is Cut as isUntold says.
func checkMP3(f *os.File, start, size int64) (what model.Damage, untold bool, err error) {
	if start >= size {
		return model.Cut, false, nil
	}
	w, err := mp3Window(f, start, size)
	if err != nil {
		return model.Whole, false, err
	}
	what, untold = walkMP3(w, start)
	if w.err != nil {
		return model.Whole, false, w.err
	}
	return what, untold, nil
}

// mp3Window is a window on the sound between the tags.
func mp3Window(f *os.File, start, size int64) (*window, error) {
	end, err := beforeTags(f, size)
	if err == nil && end < start { // no tag is larger than all there is
		end, err = beforeID3v1(f, start, size)
	}
	if err != nil {
		return nil, err
	}
	return newWindow(f, end), nil
}

func walkMP3(w *window, start int64) (model.Damage, bool) {
	at := w.firstFrame(start, min(w.end, start+startSlack))
	if at < 0 {
		return model.Alien, false
	}
	promised := frameCount(w.from(at, startSlack))
	count, part := 0, false
	if promised > 0 {
		at += int64(mp3Frame(w.from(at, mp3Head)))
	}
	for at < w.end {
		head := w.from(at, mp3Head)
		long := mp3Frame(head)
		if long == 0 {
			// Zeros or odd bytes behind the last frame are no sound; if
			// frames go on later, some are missing here.
			part = w.end-at < mp3Head && len(head) > 0 && head[0] == 0xff
			if w.firstFrame(at, w.end) >= 0 {
				return model.Holed, false
			}
			// A download that had its space reserved.
			if !part && promised <= 1 && w.reserved(at) {
				return model.Cut, false
			}
			break
		}
		at += int64(long)
		count++
	}
	// The last frame may reach beyond the file: it counts as there, in part.
	part = part || at > w.end
	return mp3End(promised, count, part), part && promised <= 1
}

// countMP3 adds up how long the frames in a row play and how many bytes they
// have; 0 if the file says itself how many there are.
func (w *window) countMP3(start int64) (long time.Duration, bytes int64) {
	first := w.firstFrame(start, min(w.end, start+startSlack))
	if first < 0 || frameCount(w.from(first, startSlack)) > 1 {
		return 0, 0
	}
	at := first
	for at < w.end {
		head := w.from(at, mp3Head)
		size := mp3Frame(head)
		if size == 0 {
			break
		}
		long += mp3Plays(head)
		at += int64(size)
	}
	return long, at - first
}

// mp3End judges an end: so many frames promised (0 or 1: not told) and there,
// and whether one is there in part only. One fewer than promised is usual.
func mp3End(promised, there int, part bool) model.Damage {
	lacking := 0
	if promised > 1 {
		lacking = promised - there
	}
	switch {
	// Without a count nobody knows how much lacks.
	case lacking >= frayedFrames || part && promised <= 1:
		return model.Cut
	case part || lacking > 1:
		return model.Frayed
	}
	return model.Whole
}

// reserved says whether what lies behind the last frame is space that was
// never filled: many zeros, at most behind the begun head of a frame.
func (w *window) reserved(at int64) bool {
	if w.end-at <= endSlack {
		return false
	}
	first := w.from(at, mp3Head)
	return len(first) > 0 && (first[0] == 0xff || first[0] == 0 && w.zeros(at)) && w.zeros(at+mp3Head-1)
}

// firstFrame finds the first of several frames in a row from at on; -1 if
// there is none before end.
func (w *window) firstFrame(at, end int64) int64 {
	for ; at < end; at++ {
		if at = w.find(0xff, at, end); at < 0 {
			return -1
		}
		next, n := at, 0
		for n < chained && next < w.end {
			long := mp3Frame(w.from(next, mp3Head))
			if long == 0 {
				break
			}
			next += int64(long)
			n++
		}
		if n == chained {
			return at
		}
	}
	return -1
}

// firstFrame is that of a window, for the begin of a file.
func firstFrame(data []byte, at, end int) int {
	return int(newWindow(bytes.NewReader(data), int64(len(data))).firstFrame(int64(at), int64(end)))
}

// Bit rates in kbit/s by version (1, or 2 and 2.5) and layer.
var (
	rates1 = [4][16]int{
		1: {0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
		2: {0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
		3: {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
	}
	rates2 = [4][16]int{
		1: {0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
		2: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
		3: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	}
	hertz = [3]int{44100, 48000, 32000}
)

// mp3Kind reads version (3 is 1, 2 is 2, 0 is 2.5) and layer of a frame.
func mp3Kind(head []byte) (version byte, layer int) {
	return head[1] >> 3 & 3, 4 - int(head[1]>>1&3)
}

// mp3Hertz is the sample rate of a frame.
func mp3Hertz(head []byte) int {
	hz := hertz[head[2]>>2&3]
	switch version, _ := mp3Kind(head); version {
	case 2:
		return hz / 2
	case 0:
		return hz / 4
	}
	return hz
}

// mp3Plays is how long a frame plays.
func mp3Plays(head []byte) time.Duration {
	samples := 1152
	switch version, layer := mp3Kind(head); {
	case layer == 1:
		samples = 384
	case layer == 3 && version != 3:
		samples = 576
	}
	return time.Duration(samples) * time.Second / time.Duration(mp3Hertz(head))
}

// mp3Frame returns the length of the frame data begins with, 0 if none.
func mp3Frame(data []byte) int {
	if len(data) < mp3Head || data[0] != 0xff || data[1]&0xe0 != 0xe0 {
		return 0
	}
	version, layer := mp3Kind(data)
	rate, freq := data[2]>>4, int(data[2]>>2&3)
	if version == 1 || layer == 4 || rate == 0 || rate == 15 || freq == 3 {
		return 0
	}

	table, hz := &rates1, mp3Hertz(data)
	if version != 3 {
		table = &rates2
	}
	bits, pad := table[layer][rate]*1000, int(data[2]>>1&1)
	switch {
	case layer == 1:
		return (12*bits/hz + pad) * 4
	case layer == 3 && version != 3:
		return 72*bits/hz + pad
	}
	return 144*bits/hz + pad
}

// frameCount is what the first frame says of those after it; 0 if nothing.
func frameCount(data []byte) int {
	data = data[:min(mp3Frame(data), len(data))]
	for _, name := range []string{"Xing", "Info"} {
		// The number is there if the flag says so.
		if at := bytes.Index(data[:min(len(data), 48)], []byte(name)); at >= 0 && len(data) >= at+12 {
			if data[at+7]&1 == 0 {
				return 1
			}
			return max(1, int(binary.BigEndian.Uint32(data[at+8:])))
		}
	}
	if len(data) >= 54 && string(data[36:40]) == "VBRI" {
		return max(1, int(binary.BigEndian.Uint32(data[50:])))
	}
	return 0
}

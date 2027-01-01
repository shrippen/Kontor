package scan

import (
	"encoding/binary"
	"math/bits"
	"os"

	"kontor/internal/model"
)

const (
	// flacHeadMax is the most bytes the head of a frame has.
	flacHeadMax = 16
	// zeroTail are the zeros at the end that tell a download that had its space
	// reserved and broke off. They leave a checksum of 0 as it is, so the frame
	// seems to reach to their end.
	zeroTail = 3
	// flacRest is the most some programs leave behind the last frame: 15 to
	// 31 bytes in the files seen.
	flacRest = 64
)

// checkFLAC walks the frames. A frame does not say how long it is; it ends
// where the next one's head begins, and its last two bytes are a checksum
// over it all:
//
//	fLaC | metadata ... | head(number) sound crc16 | head(number+1) ...
//
// The metadata says how many samples there are; 0 is "not known". More than
// that many are no damage.
func checkFLAC(f *os.File, start, size int64) (model.Damage, error) {
	at, stream, err := flacStart(f, start)
	if err != nil {
		return cutOr(err)
	}
	if at < 0 {
		return model.Alien, nil
	}
	if at > size {
		return model.Cut, nil
	}
	end, err := beforeID3v1(f, at, size)
	if err != nil {
		return model.Whole, err
	}

	w := newWindow(f, end)
	what := walkFLAC(w, at, stream)
	if w.err != nil {
		return model.Whole, w.err
	}
	return what, nil
}

// beforeID3v1 is where the sound ends that begins at start: before the old
// tags.
func beforeID3v1(f *os.File, start, size int64) (int64, error) {
	tail := make([]byte, min(size-start, id3v1Size))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil {
		return 0, err
	}
	return size - int64(len(tail)-len(withoutID3v1(tail))), nil
}

// walkFLAC goes from frame to frame, the first at at, and compares the
// samples with the total.
func walkFLAC(w *window, at int64, stream flacStream) model.Damage {
	if at >= w.end {
		return model.Cut
	}
	head, ok := w.flacHead(at)
	if !ok || head.number != 0 {
		return model.Holed
	}
	if stream.total == 0 && w.end-at > zeroTail && w.zeros(w.end-zeroTail) {
		return model.Cut
	}
	var samples uint64
	for at < w.end {
		end, next := w.frameEnd(at, head)
		if end < 0 {
			return w.brokenFrame(at, head, samples, stream)
		}
		samples += head.samples
		at = end
		if at < w.end && next.number != head.following() {
			return model.Holed
		}
		head = next
	}
	if stream.total == 0 || samples >= stream.total {
		return model.Whole
	}
	return stream.lacking(samples)
}

// brokenFrame judges a frame at start without an end, behind so many samples.
func (w *window) brokenFrame(start int64, head frame, samples uint64, stream flacStream) model.Damage {
	// The last frame of a cut file is broken too, but nothing whole comes
	// after it.
	if w.anotherFrame(start+1, head) {
		return model.Holed
	}
	// This frame holds the last samples, and something follows it.
	if samples+head.samples == stream.total && w.leftBehind(start) {
		return model.Whole
	}
	// Not one whole frame: more than the end lacks.
	if samples == 0 {
		return model.Cut
	}
	return stream.lacking(samples)
}

// flacStream is what the metadata says of the sound; 0: not known.
type flacStream struct{ total, rate uint64 }

// lacking judges an end with only so many samples whole: less than half a
// second is the last moment.
func (s flacStream) lacking(samples uint64) model.Damage {
	if s.total > 0 && s.total-min(samples, s.total) < s.rate/2 {
		return model.Frayed
	}
	return model.Cut
}

// leftBehind says whether the frame at start ends shortly before the file
// does: where its checksum comes out. By chance it does at 1 of 65536 places,
// so the samples must tell too that this is the last frame.
func (w *window) leftBehind(start int64) bool {
	at := max(start+2, w.end-flacRest)
	for crc := w.crc16(0, start, at); at < w.end; at++ {
		if crc == 0 {
			return true
		}
		crc = w.crc16(crc, at, at+1)
	}
	return false
}

// flacStart returns where the frames begin and what the metadata promises;
// -1 if this is no FLAC.
func flacStart(f *os.File, at int64) (int64, flacStream, error) {
	var stream flacStream
	head := make([]byte, 4)
	if _, err := f.ReadAt(head, at); err != nil {
		return 0, stream, err
	}
	if string(head) != "fLaC" {
		return -1, stream, nil
	}
	at += 4
	for last := false; !last; {
		if _, err := f.ReadAt(head, at); err != nil {
			return 0, stream, err
		}
		last = head[0]&0x80 != 0
		if head[0]&0x7f == 0 { // STREAMINFO: rate 20 bits, samples 36
			info := make([]byte, 18)
			if _, err := f.ReadAt(info, at+4); err != nil {
				return 0, stream, err
			}
			both := binary.BigEndian.Uint64(info[10:])
			stream = flacStream{total: both & (1<<36 - 1), rate: both >> 44}
		}
		at += 4 + int64(head[1])<<16 + int64(head[2])<<8 + int64(head[3])
	}
	return at, stream, nil
}

// frame is the head of a FLAC frame. number counts frames, or samples
// where their size varies.
type frame struct {
	number, samples uint64
	varies          bool
}

func (h frame) following() uint64 {
	if h.varies {
		return h.number + h.samples
	}
	return h.number + 1
}

func (w *window) flacHead(at int64) (frame, bool) { return flacHead(w.from(at, flacHeadMax)) }

// frameEnd returns where the frame that begins at start ends, and the head
// behind it; -1 if no end with the right checksum is there.
func (w *window) frameEnd(start int64, head frame) (int64, frame) {
	var crc uint16
	done := start
	for at := start + 2; ; at++ {
		if at = w.find(0xff, at, w.end); at < 0 {
			break
		}
		next, ok := w.flacHead(at)
		if !ok || next.varies != head.varies {
			continue
		}
		crc = w.crc16(crc, done, at)
		done = at
		// Over the frame and its checksum together the result is 0.
		if crc == 0 {
			return at, next
		}
	}
	if w.crc16(crc, done, w.end) == 0 {
		return w.end, frame{}
	}
	return -1, frame{}
}

// crc16 goes on with a checksum over the bytes from at to end.
func (w *window) crc16(crc uint16, at, end int64) uint16 {
	for at < end {
		part := w.from(at, 1)
		if len(part) == 0 {
			return crc
		}
		part = part[:min(int64(len(part)), end-at)]
		crc = flacCRC16(crc, part)
		at += int64(len(part))
	}
	return crc
}

// anotherFrame says whether a whole frame comes from at on.
func (w *window) anotherFrame(at int64, broken frame) bool {
	for ; at < w.end; at++ {
		if at = w.find(0xff, at, w.end); at < 0 {
			return false
		}
		head, ok := w.flacHead(at)
		if !ok || head.number <= broken.number {
			continue
		}
		if end, _ := w.frameEnd(at, head); end >= 0 {
			return true
		}
	}
	return false
}

// flacHead reads the head of a frame, if data begins with one: its own
// checksum tells it from sound that looks alike.
func flacHead(data []byte) (frame, bool) {
	if len(data) < 6 || data[0] != 0xff || data[1]&0xfe != 0xf8 || data[2]>>4 == 0 || data[2]&0xf == 0xf || data[3]&1 != 0 {
		return frame{}, false
	}
	number, size := flacNumber(data[4:])
	at := 4 + size
	// Behind the number come at most four bytes more and the checksum.
	if size == 0 || len(data) < at+5 {
		return frame{}, false
	}

	samples, size := flacSamples(data[2]>>4, data[at:])
	at += size
	switch data[2] & 0xf { // the rate, if it is no usual one
	case 12:
		at++
	case 13, 14:
		at += 2
	}
	return frame{number: number, samples: samples, varies: data[1]&1 != 0}, flacCRC8(data[:at]) == data[at]
}

// flacNumber reads the number of a frame and how many bytes it takes; 0 if
// it is none. It is written like a character in UTF-8, up to 36 bits.
func flacNumber(data []byte) (uint64, int) {
	size := bits.LeadingZeros8(^data[0])
	if size == 0 {
		return uint64(data[0]), 1
	}
	if size == 1 || size == 8 || len(data) < size {
		return 0, 0
	}
	number := uint64(data[0] & (0x7f >> size))
	for _, b := range data[1:size] {
		if b&0xc0 != 0x80 {
			return 0, 0
		}
		number = number<<6 | uint64(b&0x3f)
	}
	return number, size
}

// flacSamples returns how many samples a frame has, by its code, and how
// many bytes of rest say so.
func flacSamples(code byte, rest []byte) (uint64, int) {
	switch {
	case code == 1:
		return 192, 0
	case code <= 5:
		return 576 << (code - 2), 0
	case code == 6:
		return uint64(rest[0]) + 1, 1
	case code == 7:
		return uint64(binary.BigEndian.Uint16(rest)) + 1, 2
	}
	return 256 << (code - 8), 0
}

func flacCRC8(data []byte) (c byte) {
	for _, b := range data {
		c ^= b
		for range 8 {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
		}
	}
	return c
}

var flacTable = func() (t [256]uint16) {
	for i := range t {
		c := uint16(i) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x8005
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

func flacCRC16(c uint16, data []byte) uint16 {
	for _, b := range data {
		c = c<<8 ^ flacTable[byte(c>>8)^b]
	}
	return c
}

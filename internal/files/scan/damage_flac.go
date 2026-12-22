package scan

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/bits"
	"os"

	"kontor/internal/model"
)

// checkFLAC walks the frames. A frame does not say how long it is; it ends
// where the next one's head begins, and its last two bytes are a checksum
// over it all:
//
//	fLaC | metadata ... | head(number) sound crc16 | head(number+1) ...
//
// The metadata says how many samples there are; 0 is "not known".
func checkFLAC(f *os.File, start, size int64) (model.Damage, error) {
	at, total, err := flacStart(f, start)
	if err != nil {
		return cutOr(err)
	}
	if at < 0 {
		return model.Alien, nil
	}
	if at > size {
		return model.Cut, nil
	}
	data := make([]byte, size-at)
	if _, err := f.ReadAt(data, at); err != nil && !errors.Is(err, io.EOF) {
		return model.Whole, err
	}
	return walkFLAC(withoutID3v1(data), total), nil
}

// walkFLAC goes from frame to frame and compares the samples with the
// total.
func walkFLAC(data []byte, total uint64) model.Damage {
	head, ok := flacHead(data)
	if !ok && len(data) == 0 {
		return model.Cut
	}
	if !ok || head.number != 0 {
		return model.Holed
	}
	if total == 0 && zerosBehind(data) {
		return model.Cut
	}
	var samples uint64
	for len(data) > 0 {
		size, next := frameEnd(data, head)
		if size == 0 {
			// The last frame of a cut file is broken too, but nothing
			// whole comes after it.
			if anotherFrame(data[1:], head) {
				return model.Holed
			}
			return model.Cut
		}
		samples += head.samples
		data = data[size:]
		if len(data) > 0 && next.number != head.following() {
			return model.Holed
		}
		head = next
	}
	switch {
	case total == 0 || samples == total:
		return model.Whole
	case samples < total:
		return model.Cut
	}
	return model.Holed
}

// zerosBehind says whether zeros follow the last frame: a download that had
// its space reserved and broke off. They leave a checksum of 0 as it is, so
// the frame seems to reach to their end.
func zerosBehind(data []byte) bool {
	n := len(data) - 3
	return n > 0 && data[n]|data[n+1]|data[n+2] == 0
}

// flacStart returns where the frames begin and how many samples the
// metadata promises; -1 if this is no FLAC.
func flacStart(f *os.File, at int64) (int64, uint64, error) {
	head := make([]byte, 4)
	if _, err := f.ReadAt(head, at); err != nil {
		return 0, 0, err
	}
	if string(head) != "fLaC" {
		return -1, 0, nil
	}
	at += 4
	var total uint64
	for last := false; !last; {
		if _, err := f.ReadAt(head, at); err != nil {
			return 0, 0, err
		}
		last = head[0]&0x80 != 0
		if head[0]&0x7f == 0 { // STREAMINFO: the samples are 36 bits
			info := make([]byte, 18)
			if _, err := f.ReadAt(info, at+4); err != nil {
				return 0, 0, err
			}
			total = binary.BigEndian.Uint64(info[10:]) & (1<<36 - 1)
		}
		at += 4 + int64(head[1])<<16 + int64(head[2])<<8 + int64(head[3])
	}
	return at, total, nil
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

// frameEnd returns the length of the frame data begins with, and the head
// behind it; 0 if no end with the right checksum is there.
func frameEnd(data []byte, head frame) (int, frame) {
	var crc uint16
	done := 0
	for at := 2; ; at++ {
		hop := bytes.IndexByte(data[at:], 0xff)
		if hop < 0 {
			break
		}
		at += hop
		next, ok := flacHead(data[at:])
		if !ok || next.varies != head.varies {
			continue
		}
		crc = flacCRC16(crc, data[done:at])
		done = at
		// Over the frame and its checksum together the result is 0.
		if crc == 0 {
			return at, next
		}
	}
	if flacCRC16(crc, data[done:]) == 0 {
		return len(data), frame{}
	}
	return 0, frame{}
}

// anotherFrame says whether a whole frame comes later in data.
func anotherFrame(data []byte, broken frame) bool {
	for at := 0; at < len(data); at++ {
		hop := bytes.IndexByte(data[at:], 0xff)
		if hop < 0 {
			return false
		}
		at += hop
		head, ok := flacHead(data[at:])
		if !ok || head.number <= broken.number {
			continue
		}
		if size, _ := frameEnd(data[at:], head); size > 0 {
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

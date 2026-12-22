package scan

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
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
	data = withoutID3v1(data)

	var samples uint64
	head, ok := flacHead(data)
	if !ok {
		if total == 0 && len(data) == 0 {
			return model.Whole, nil
		}
		return model.Holed, nil
	}
	for {
		size, next := frameEnd(data, head)
		if size == 0 {
			// The last frame of a cut file is broken too, and nothing
			// whole comes after it.
			if anotherFrame(data[1:], head) {
				return model.Holed, nil
			}
			return model.Cut, nil
		}
		samples += head.samples
		data = data[size:]
		if len(data) == 0 {
			break
		}
		if next.number != head.following() {
			return model.Holed, nil
		}
		head = next
	}
	switch {
	case total == 0 || samples == total:
		return model.Whole, nil
	case samples < total:
		return model.Cut, nil
	}
	return model.Holed, nil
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
	head := frame{varies: data[1]&1 != 0}

	// The number is written like a character in UTF-8, up to 36 bits.
	at := 4
	more := 0
	for bit := byte(0x80); data[at]&bit != 0 && bit > 0; bit >>= 1 {
		more++
	}
	switch {
	case more == 0:
		head.number = uint64(data[at])
	case more == 1 || more == 8:
		return frame{}, false
	default:
		head.number = uint64(data[at] & (0x7f >> more))
		more--
	}
	at++
	if len(data) < at+more+5 {
		return frame{}, false
	}
	for range more {
		if data[at]&0xc0 != 0x80 {
			return frame{}, false
		}
		head.number = head.number<<6 | uint64(data[at]&0x3f)
		at++
	}

	switch code := data[2] >> 4; {
	case code == 1:
		head.samples = 192
	case code <= 5:
		head.samples = 576 << (code - 2)
	case code == 6:
		head.samples = uint64(data[at]) + 1
		at++
	case code == 7:
		head.samples = uint64(binary.BigEndian.Uint16(data[at:])) + 1
		at += 2
	default:
		head.samples = 256 << (code - 8)
	}
	switch data[2] & 0xf {
	case 12:
		at++
	case 13, 14:
		at += 2
	}
	return head, at < len(data) && flacCRC8(data[:at]) == data[at]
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

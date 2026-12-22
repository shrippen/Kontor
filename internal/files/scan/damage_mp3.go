package scan

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"

	"kontor/internal/model"
)

const (
	id3v1Size = 128
	// startSlack is how much may lie before the first frame: padding that
	// some programs leave behind the tags.
	startSlack = 64 << 10
	// endSlack is how many zeros may lie behind the last frame of a file that
	// does not say how many it has.
	endSlack = 4 << 10
	// chained is how many frames in a row make sure they are frames.
	chained = 4
)

// withoutID3v1 takes the old tags from the end.
func withoutID3v1(data []byte) []byte {
	if n := len(data) - id3v1Size; n >= 0 && string(data[n:n+3]) == "TAG" {
		return data[:n]
	}
	return data
}

// checkMP3 walks from frame to frame. The first may be no sound but say how
// many follow ("Xing", "Info", or "VBRI").
func checkMP3(f *os.File, start, size int64) (model.Damage, error) {
	if start >= size {
		return model.Cut, nil
	}
	data := make([]byte, size-start)
	if _, err := f.ReadAt(data, start); err != nil && !errors.Is(err, io.EOF) {
		return model.Whole, err
	}
	data = withoutTrailer(data)

	at := firstFrame(data, 0, min(len(data), startSlack))
	if at < 0 {
		return model.Alien, nil
	}
	promised := frameCount(data[at:])
	count := 0
	if promised > 0 {
		at += mp3Frame(data[at:])
	}
	for at < len(data) {
		long := mp3Frame(data[at:])
		if long == 0 {
			// Zeros or odd bytes behind the last frame are no sound; if
			// frames go on later, some are missing here.
			if firstFrame(data, at, len(data)) >= 0 {
				return model.Holed, nil
			}
			// Cut in a head, or a download that had its space reserved.
			if len(data)-at < 4 && data[at] == 0xff || promised <= 1 && reserved(data[at:]) {
				return model.Cut, nil
			}
			break
		}
		at += long
		count++
	}
	if at > len(data) || count < promised-1 {
		return model.Cut, nil
	}
	return model.Whole, nil
}

// reserved says whether what lies behind the last frame is space that was
// never filled: many zeros, at most behind the begun head of a frame.
func reserved(rest []byte) bool {
	begun := bytes.TrimRight(rest, "\x00")
	return len(rest) > endSlack && len(begun) < 4 && (len(begun) == 0 || begun[0] == 0xff)
}

// withoutTrailer takes tags from the end: ID3v1, and APE before it.
func withoutTrailer(data []byte) []byte {
	data = withoutID3v1(data)
	const footer = 32
	if n := len(data) - footer; n >= 0 && string(data[n:n+8]) == "APETAGEX" {
		size := int64(binary.LittleEndian.Uint32(data[n+12:]))
		if binary.LittleEndian.Uint32(data[n+20:])&(1<<31) != 0 {
			size += footer // the head repeats the footer
		}
		if size <= int64(len(data)) {
			data = data[:int64(len(data))-size]
		}
	}
	return data
}

// firstFrame finds the first of several frames in a row from at on; -1 if
// there is none before end.
func firstFrame(data []byte, at, end int) int {
	for ; at < end; at++ {
		hop := bytes.IndexByte(data[at:end], 0xff)
		if hop < 0 {
			return -1
		}
		at += hop
		next, n := at, 0
		for n < chained && next < len(data) {
			long := mp3Frame(data[next:])
			if long == 0 {
				break
			}
			next += long
			n++
		}
		if n == chained {
			return at
		}
	}
	return -1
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

// mp3Frame returns the length of the frame data begins with, 0 if none.
func mp3Frame(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1]&0xe0 != 0xe0 {
		return 0
	}
	version, layer := data[1]>>3&3, 4-int(data[1]>>1&3) // version 3 is 1, 2 is 2, 0 is 2.5
	rate, freq := data[2]>>4, int(data[2]>>2&3)
	if version == 1 || layer == 4 || rate == 0 || rate == 15 || freq == 3 {
		return 0
	}

	table, hz := &rates1, hertz[freq]
	switch version {
	case 2:
		table, hz = &rates2, hz/2
	case 0:
		table, hz = &rates2, hz/4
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

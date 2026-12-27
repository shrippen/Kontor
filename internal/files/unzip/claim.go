package unzip

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// The end of a ZIP, after the list of files (APPNOTE 4.3.14 to 4.3.16). The
// first two are only there if a number does not fit into the third:
//
//	"PK\6\6" … count (8 bytes at 32) │ "PK\6\7" … where that lies (8 at 8) │ "PK\5\6" … count (2 at 10)
const (
	endMark   = "PK\x05\x06"
	endCount  = 10
	endSize   = 22
	longCount = 32
	longSize  = 56
	placeMark = "PK\x06\x07"
	placeAt   = 8
	placeSize = 20
	// maxTail is how far from its end zip.NewReader looks for this.
	maxTail = 65 * 1024
)

// claimsTooMany says whether the end names more files than Open takes:
// zip.NewReader makes room for all of them before it reads one. Every place
// that looks like an end counts, as a comment may hold a false one.
func claimsTooMany(from io.ReaderAt, size int64) (bool, error) {
	tail := make([]byte, min(size, maxTail+placeSize))
	start := size - int64(len(tail))
	if _, err := from.ReadAt(tail, start); err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}

	for at := 0; ; at++ {
		next := bytes.Index(tail[at:], []byte(endMark))
		if next < 0 || at+next+endSize > len(tail) {
			return false, nil
		}
		at += next
		count := uint64(binary.LittleEndian.Uint16(tail[at+endCount:]))
		if at >= placeSize && string(tail[at-placeSize:at-placeSize+len(placeMark)]) == placeMark {
			long := make([]byte, longSize)
			where := binary.LittleEndian.Uint64(tail[at-placeSize+placeAt:])
			if where > uint64(size) {
				continue // zip.NewReader refuses it
			}
			if _, err := from.ReadAt(long, int64(where)); err != nil && !errors.Is(err, io.EOF) {
				return false, err
			}
			count = binary.LittleEndian.Uint64(long[longCount:])
		}
		if count > maxFiles {
			return true, nil
		}
	}
}

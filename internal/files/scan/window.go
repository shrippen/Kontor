package scan

import (
	"bytes"
	"errors"
	"io"
)

// windowSize is how much of a file a window holds at a time.
const windowSize = 1 << 20

// window looks at the bytes of a file from one place to another, a part at a
// time: a file may be larger than the memory.
//
//	0 ........ at [ buf ] ........ end
type window struct {
	in  io.ReaderAt
	end int64
	at  int64
	buf []byte
	err error // the first of the reads; from then on the file seems to end
}

func newWindow(in io.ReaderAt, end int64) *window {
	return &window{in: in, end: end, buf: make([]byte, 0, max(0, min(windowSize, end)))}
}

// from returns the bytes at pos, at least n (up to windowSize) unless the end
// comes before. They hold until the next call.
func (w *window) from(pos int64, n int) []byte {
	if pos >= w.end || w.err != nil {
		return nil
	}
	want := min(int64(n), w.end-pos)
	if pos < w.at || pos+want > w.at+int64(len(w.buf)) {
		w.at, w.buf = pos, w.buf[:min(windowSize, w.end-pos)]
		if _, err := w.in.ReadAt(w.buf, pos); err != nil && !errors.Is(err, io.EOF) {
			w.err, w.buf = err, w.buf[:0]
			return nil
		}
	}
	return w.buf[pos-w.at:]
}

// find is the place of the next byte c from pos on, before end; -1 for none.
func (w *window) find(c byte, pos, end int64) int64 {
	for pos < end {
		part := w.from(pos, 1)
		if len(part) == 0 {
			return -1
		}
		part = part[:min(int64(len(part)), end-pos)]
		if hop := bytes.IndexByte(part, c); hop >= 0 {
			return pos + int64(hop)
		}
		pos += int64(len(part))
	}
	return -1
}

// zeros says whether there is nothing but zeros from pos on.
func (w *window) zeros(pos int64) bool {
	for pos < w.end {
		part := w.from(pos, 1)
		if len(part) == 0 || len(bytes.TrimLeft(part, "\x00")) > 0 {
			return false
		}
		pos += int64(len(part))
	}
	return true
}

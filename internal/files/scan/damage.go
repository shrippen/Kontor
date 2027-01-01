package scan

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
)

// short is the size of the read buffer.
const short = 64 << 10

// check reads a file and tells whether its sound is whole (E-13), by what
// the format itself says of it, without decoding:
//
//	FLAC, Ogg      each block has a checksum and a number: any change shows
//	MP3            each frame says where the next begins: a gap or a cut shows
//	M4A, M4B, WAV  the length is written in front: only a cut shows
//
// A FLAC or MP3 that does not say how long it is may lack its end unseen if
// it stops between two blocks, such an MP3 also a gap of whole blocks. So may
// a WAV written into a pipe, and RF64. Zeros in place of sound do not show in
// M4A, M4B and WAV: there they may be silence.
// A FLAC or MP3 that lacks only its last moment is Frayed.
// Other formats are always Whole.
func check(abs string) (model.Damage, error) {
	f, err := files.Open(abs)
	if err != nil {
		return model.Whole, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return model.Whole, err
	}
	if info.Size() == 0 {
		return model.Cut, nil
	}

	start, err := afterID3(f)
	if err != nil {
		return model.Whole, err
	}
	ext, err := soundExt(abs)
	if err != nil {
		return model.Whole, err
	}
	switch ext {
	case ".flac":
		return checkFLAC(f, start, info.Size())
	case ".mp3":
		what, _, err := checkMP3(f, start, info.Size())
		return what, err
	case ".ogg", ".opus":
		return checkOgg(f, start)
	case ".m4a", ".m4b":
		return checkMP4(f, start, info.Size())
	case ".wav":
		return checkWAV(f, start, info.Size())
	}
	return model.Whole, nil
}

// soundExt is the ending of what a file holds, else that of its name: a FLAC
// called ".mp3" is no broken MP3.
func soundExt(abs string) (string, error) {
	format, err := misnamed(abs)
	if err != nil || format == model.FormatUnknown {
		return strings.ToLower(filepath.Ext(abs)), err
	}
	return format.Ext(), nil
}

// Check tells whether the sound of one file is whole, and which file that
// was. A file written to meanwhile is an error: nothing is known of it. One
// that is there but cannot be read is Unread, with the error that says why.
func Check(folders files.Folders, place model.Place) (model.Damage, model.File, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return model.Whole, model.File{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return model.Whole, model.File{}, err
	}
	what, cause := check(abs)
	if cause != nil {
		what = model.Unread
	}
	after, err := os.Stat(abs)
	if err != nil {
		return model.Whole, model.File{}, err
	}
	if !os.SameFile(info, after) || !info.ModTime().Equal(after.ModTime()) {
		return model.Whole, model.File{}, errWritten
	}
	return what, model.File{Name: filepath.Base(abs), Size: after.Size(), Changed: after.ModTime(), Touched: touched(after)}, cause
}

// errWritten means a file was written to while it was checked.
var errWritten = errors.New("written to during the check")

// afterID3 returns where the sound begins behind ID3v2 tags in front.
func afterID3(f *os.File) (int64, error) {
	var at int64
	for {
		head := make([]byte, 10)
		if _, err := f.ReadAt(head, at); errors.Is(err, io.EOF) || err == nil && string(head[:3]) != "ID3" {
			return at, nil
		} else if err != nil {
			return 0, err
		}
		// Four times seven bits; a footer repeats the head.
		size := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		if head[5]&0x10 != 0 {
			size += 10
		}
		at += 10 + size
	}
}

// checkMP4 walks the boxes: length, name, content. The last must end where
// the file does, and the index (moov) and the sound (mdat) must be there.
func checkMP4(f *os.File, start, size int64) (model.Damage, error) {
	// ID3v1 tags behind the last box are none.
	tail := make([]byte, 3)
	if n := size - id3v1Size; n > 0 {
		if _, err := f.ReadAt(tail, n); err != nil {
			return model.Whole, err
		}
		if string(tail) == "TAG" {
			size = n
		}
	}

	seen := map[string]bool{}
	for at := start; at < size; {
		name, long, err := mp4Box(f, at, size)
		if err != nil {
			return cutOr(err)
		}
		if at == start && !model.MP4Top(name) {
			return model.Alien, nil
		}
		if long < 8 {
			return model.Holed, nil
		}
		seen[name] = true
		if at += long; at > size {
			return model.Cut, nil
		}
	}
	if !seen["moov"] || !seen["mdat"] {
		return model.Cut, nil
	}
	return model.Whole, nil
}

// mp4Box reads the name and the length of the box at a place.
func mp4Box(f *os.File, at, size int64) (string, int64, error) {
	head := make([]byte, 16)
	if _, err := f.ReadAt(head[:8], at); err != nil {
		return "", 0, err
	}
	name, long := string(head[4:8]), int64(binary.BigEndian.Uint32(head))
	switch long {
	case 0: // up to the end
		return name, size - at, nil
	case 1: // too long for four bytes: eight more follow
		_, err := f.ReadAt(head[8:], at+8)
		return name, int64(binary.BigEndian.Uint64(head[8:])), err
	}
	return name, long, nil
}

// checkWAV compares the length in front with the file's. A program that
// wrote into a pipe left 0 or the highest number there, as does RF64, whose
// length does not fit.
func checkWAV(f *os.File, start, size int64) (model.Damage, error) {
	head := make([]byte, 12)
	if _, err := f.ReadAt(head, start); errors.Is(err, io.EOF) {
		return model.Cut, nil
	} else if err != nil {
		return model.Whole, err
	}
	if kind := string(head[:4]); kind != "RIFF" && kind != "RF64" || string(head[8:]) != "WAVE" {
		return model.Alien, nil
	}
	const unknown = 0xffffff00
	if long := int64(binary.LittleEndian.Uint32(head[4:])); long < unknown && start+8+long > size {
		return model.Cut, nil
	}
	return model.Whole, nil
}

// oggHead is the size of a page's head without the list of its parts.
const oggHead = 27

// checkOgg walks the pages: each has a checksum over itself, a number, and
// the first and the last of a stream a mark.
func checkOgg(f *os.File, start int64) (model.Damage, error) {
	const first, last = 2, 4
	in := bufio.NewReaderSize(io.NewSectionReader(f, start, 1<<62), short)
	space := make([]byte, oggHead+255+255*255)
	next := map[uint32]uint32{} // the number due, by stream
	open := map[uint32]bool{}   // streams that have not ended
	for {
		page, err := oggPage(in, space)
		if err == io.EOF && len(next) > 0 && len(open) == 0 {
			return model.Whole, nil
		}
		if err != nil {
			return cutOr(err)
		}
		if page == nil {
			return oggRest(in, len(next), len(open))
		}

		stream, number := binary.LittleEndian.Uint32(page[14:]), binary.LittleEndian.Uint32(page[18:])
		due, known := next[stream]
		if !oggSound(page) || known && number != due || !known && page[5]&first == 0 {
			return model.Holed, nil
		}
		next[stream] = number + 1
		if !known {
			open[stream] = true
		}
		// Some encoders mark several pages as the last.
		if page[5]&last != 0 {
			delete(open, stream)
		}
	}
}

const (
	// oggMark begins a page.
	oggMark = "OggS"
	// oggChunk is how much is searched for one at a time.
	oggChunk = 64 << 10
)

// oggRest judges what is no page: behind the end of every stream it is no
// sound, e.g. zeros, unless pages go on after it.
func oggRest(in io.Reader, streams, open int) (model.Damage, error) {
	if streams == 0 {
		return model.Alien, nil
	}
	if open > 0 {
		return model.Holed, nil
	}

	// A part at a time, each behind the last bytes of the one before.
	const keep = len(oggMark) - 1
	part := make([]byte, keep+oggChunk)
	for {
		n, err := io.ReadFull(in, part[keep:])
		if bytes.Contains(part[:keep+n], []byte(oggMark)) {
			return model.Holed, nil
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return model.Whole, nil
		}
		if err != nil {
			return model.Whole, err
		}
		copy(part, part[n:])
	}
}

// oggPage reads the next page into space; nil if there is none here.
// io.EOF means the file ends where a page does.
func oggPage(in io.Reader, space []byte) ([]byte, error) {
	n, err := io.ReadFull(in, space[:oggHead])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	if !strings.HasPrefix("OggS", string(space[:min(n, 4)])) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	list := space[oggHead : oggHead+int(space[26])]
	if _, err := io.ReadFull(in, list); err != nil {
		return nil, within(err)
	}
	start := oggHead + len(list)
	end := start
	for _, n := range list {
		end += int(n)
	}
	if _, err := io.ReadFull(in, space[start:end]); err != nil {
		return nil, within(err)
	}
	return space[:end], nil
}

// within makes an end between two parts of a page one inside it; a failure
// of the disk stays what it is.
func within(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// oggSound says whether a page has the checksum it names, which counts as
// zeros itself.
func oggSound(page []byte) bool {
	sum := binary.LittleEndian.Uint32(page[22:])
	clear(page[22:26])
	return oggCRC(page) == sum
}

// cutOr is Cut where the file ended too early.
func cutOr(err error) (model.Damage, error) {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return model.Cut, nil
	}
	return model.Whole, err
}

var oggTable = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&(1<<31) != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

func oggCRC(data []byte) (c uint32) {
	for _, b := range data {
		c = c<<8 ^ oggTable[byte(c>>24)^b]
	}
	return c
}

// isUntold says whether a file is Cut by what an MP3 that does not say how
// long it is cannot tell: it ends inside a frame, and only its sound can say
// how much lacks.
func isUntold(folders files.Folders, place model.Place) (untold bool, err error) {
	err = withMP3(folders, place, func(f *os.File, start, size int64) error {
		_, untold, err = checkMP3(f, start, size)
		return err
	})
	return untold, err
}

// Counted is how long the sound of an MP3 is that does not say so, by its
// frames: what TagLib says of one with a changing bit rate is a guess from the
// first. 0 if the file says it, or is none.
func Counted(folders files.Folders, place model.Place) (long time.Duration, err error) {
	err = withMP3(folders, place, func(f *os.File, start, size int64) error {
		w, err := mp3Window(f, start, size)
		if err != nil {
			return err
		}
		at := w.firstFrame(start, min(w.end, start+startSlack))
		if at < 0 || frameCount(w.from(at, startSlack)) > 1 {
			return w.err
		}
		for at < w.end {
			head := w.from(at, mp3Head)
			size := mp3Frame(head)
			if size == 0 {
				break
			}
			long += mp3Plays(head)
			at += int64(size)
		}
		return w.err
	})
	return long, err
}

// withMP3 opens a file and says where its sound begins and how large it is;
// do is not called if it is no MP3.
func withMP3(folders files.Folders, place model.Place, do func(f *os.File, start, size int64) error) error {
	abs, err := folders.Abs(place)
	if err != nil {
		return err
	}
	if ext, err := soundExt(abs); err != nil || ext != ".mp3" {
		return err
	}
	f, err := files.Open(abs)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	start, err := afterID3(f)
	if err != nil {
		return err
	}
	return do(f, start, info.Size())
}

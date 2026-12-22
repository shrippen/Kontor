package scan

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kontor/internal/model"
)

// short is the size of the read buffer.
const short = 64 << 10

// check reads a file and tells whether its sound is whole (E-13), by what
// the format itself says of it, without decoding:
//
//	FLAC, Ogg  each block has a checksum and a number: any change shows
//	MP3        each frame says where the next begins: a gap or a cut shows
//	MP4, WAV   the length is written in front: only a cut shows
//
// Other formats are always Whole.
func check(abs string) (model.Damage, error) {
	f, err := os.Open(abs)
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
	switch strings.ToLower(filepath.Ext(abs)) {
	case ".flac":
		return checkFLAC(f, start, info.Size())
	case ".mp3":
		return checkMP3(f, start, info.Size())
	case ".ogg", ".oga", ".opus":
		return checkOgg(f)
	case ".m4a", ".m4b", ".mp4":
		return checkMP4(f, info.Size())
	case ".wav":
		return checkWAV(f, info.Size())
	}
	return model.Whole, nil
}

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
func checkMP4(f *os.File, size int64) (model.Damage, error) {
	head := make([]byte, 16)
	index, sound := false, false
	for at := int64(0); at < size; {
		n, err := f.ReadAt(head, at)
		if err != nil && !errors.Is(err, io.EOF) {
			return model.Whole, err
		}
		if n < 8 {
			return model.Cut, nil
		}
		if at == 0 && string(head[4:8]) != "ftyp" {
			return model.Alien, nil
		}
		index = index || string(head[4:8]) == "moov"
		sound = sound || string(head[4:8]) == "mdat"
		long := int64(binary.BigEndian.Uint32(head))
		switch {
		case long == 0: // up to the end
			long = size - at
		case long == 1 && n == 16:
			long = int64(binary.BigEndian.Uint64(head[8:]))
		}
		if long < 8 {
			return model.Holed, nil
		}
		if at += long; at > size {
			return model.Cut, nil
		}
	}
	if !index || !sound {
		return model.Cut, nil
	}
	return model.Whole, nil
}

// checkWAV compares the length in front with the file's. A program that
// wrote into a pipe left 0 or the highest number there.
func checkWAV(f *os.File, size int64) (model.Damage, error) {
	head := make([]byte, 12)
	if _, err := f.ReadAt(head, 0); errors.Is(err, io.EOF) {
		return model.Cut, nil
	} else if err != nil {
		return model.Whole, err
	}
	if string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return model.Alien, nil
	}
	const unknown = 0xffffff00
	if long := int64(binary.LittleEndian.Uint32(head[4:])); long < unknown && long+8 > size {
		return model.Cut, nil
	}
	return model.Whole, nil
}

// checkOgg walks the pages: each has a checksum over itself, a number, and
// the last a mark.
func checkOgg(f *os.File) (model.Damage, error) {
	const headSize, last = 27, 4
	in := bufio.NewReaderSize(io.NewSectionReader(f, 0, 1<<62), short)
	page := make([]byte, headSize+255+255*255)
	next := map[uint32]uint32{} // by stream
	open := 0                   // streams that have not ended
	for first := true; ; first = false {
		if _, err := io.ReadFull(in, page[:headSize]); err == io.EOF && !first {
			if open > 0 {
				return model.Cut, nil
			}
			return model.Whole, nil
		} else if err != nil {
			return cutOr(err)
		}
		if string(page[:4]) != "OggS" {
			if first {
				return model.Alien, nil
			}
			return model.Holed, nil
		}

		parts := int(page[26])
		if _, err := io.ReadFull(in, page[headSize:headSize+parts]); err != nil {
			return cutOr(err)
		}
		end := headSize + parts
		for _, n := range page[headSize : headSize+parts] {
			end += int(n)
		}
		if _, err := io.ReadFull(in, page[headSize+parts:end]); err != nil {
			return cutOr(err)
		}

		sum := binary.LittleEndian.Uint32(page[22:])
		clear(page[22:26])
		stream, number := binary.LittleEndian.Uint32(page[14:]), binary.LittleEndian.Uint32(page[18:])
		want, known := next[stream]
		if oggCRC(page[:end]) != sum || known && number != want {
			return model.Holed, nil
		}
		next[stream] = number + 1
		if !known {
			open++
		}
		if page[5]&last != 0 {
			open--
		}
	}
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

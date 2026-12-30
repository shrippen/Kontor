// Package audio hashes the sound of a file without its tags. Two files with
// the same hash play the same, whatever was written into their tags. It
// exists because TagLib does not report a full disk: it moves the sound to
// make room for tags and leaves a file cut short.
package audio

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrFormat means the sound of this format cannot be told from its tags.
var ErrFormat = errors.New("cannot check the sound of this format")

var errBroken = errors.New("file is cut short or broken")

// ErrSound means the copy that got the tags is broken, not the file it is of:
// TagLib says nothing when the disk is full.
var ErrSound = errors.New("writing the tags damaged the sound (disk full?)")

// Sum returns the hash of the sound in a file.
func Sum(path string) (string, error) {
	file, err := open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", err
	}

	out := sha256.New()
	src := source{file: file, size: info.Size()}
	err = ErrFormat
	if sum := reader(path); sum != nil {
		err = sum(src, out)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(out.Sum(nil)), nil
}

// Known says whether Sum can read the format of a file, by its extension.
func Known(path string) bool { return reader(path) != nil }

// reader is what hashes the sound of a format, or nil.
func reader(path string) func(source, hash.Hash) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".flac":
		return source.flac
	case ".mp3", ".aac":
		return source.mpeg
	case ".m4a", ".m4b", ".alac":
		return source.mp4
	case ".ogg", ".opus":
		return source.ogg
	case ".wav":
		return func(s source, out hash.Hash) error { return s.chunks(out, binary.LittleEndian, "data") }
	case ".aif", ".aiff":
		return func(s source, out hash.Hash) error { return s.chunks(out, binary.BigEndian, "SSND") }
	case ".wma":
		return source.asf
	}
	return nil
}

// source is a file with its size.
type source struct {
	file *os.File
	size int64
}

// at reads n bytes; less is an error.
func (s source) at(pos int64, n int) ([]byte, error) {
	buf := make([]byte, n)
	if pos < 0 || pos+int64(n) > s.size {
		return nil, errBroken
	}
	_, err := s.file.ReadAt(buf, pos)
	return buf, err
}

// add hashes the bytes from start to end, which must exist.
func (s source) add(out hash.Hash, start, end int64) error {
	if start < 0 || start >= end || end > s.size {
		return errBroken
	}
	_, err := io.Copy(out, io.NewSectionReader(s.file, start, end-start))
	return err
}

// flac: "fLaC", blocks of metadata, then frames to the end. Block 0 says how
// many samples there must be, and their MD5; it is part of the hash.
func (s source) flac(out hash.Hash) error {
	pos, err := s.afterID3(0)
	if err != nil {
		return err
	}
	magic, err := s.at(pos, 4)
	if err != nil {
		return err
	}
	if string(magic) != "fLaC" {
		return errBroken
	}

	pos += 4
	for last := false; !last; {
		head, err := s.at(pos, 4)
		if err != nil {
			return err
		}
		length := int64(head[1])<<16 | int64(head[2])<<8 | int64(head[3])
		if head[0]&0x7f == 0 {
			if err := s.add(out, pos+4, pos+4+length); err != nil {
				return err
			}
		}
		last = head[0]&0x80 != 0
		pos += 4 + length
	}
	end, err := s.beforeID3v1(s.size)
	if err != nil {
		return err
	}
	return s.add(out, pos, end)
}

// mpeg: ID3v2 tags, frames, then maybe APE and ID3v1 tags.
func (s source) mpeg(out hash.Hash) error {
	start, err := s.afterID3(0)
	if err != nil {
		return err
	}
	end, err := s.beforeID3v1(s.size)
	if err != nil {
		return err
	}
	end, err = s.beforeAPE(end)
	if err != nil {
		return err
	}
	return s.add(out, start, end)
}

// afterID3 skips ID3v2 tags: "ID3", version, flags, size in 4 × 7 bits.
func (s source) afterID3(pos int64) (int64, error) {
	const headSize, footerFlag = 10, 0x10
	for {
		head, err := s.at(pos, headSize)
		if err != nil || string(head[:3]) != "ID3" {
			return pos, err
		}
		pos += headSize + (int64(head[6])<<21 | int64(head[7])<<14 | int64(head[8])<<7 | int64(head[9]))
		if head[5]&footerFlag != 0 {
			pos += headSize
		}
	}
}

// beforeID3v1 leaves out the 128 bytes "TAG…" at the end.
func (s source) beforeID3v1(end int64) (int64, error) {
	const tagSize = 128
	if end < tagSize {
		return end, nil
	}
	head, err := s.at(end-tagSize, 3)
	if err == nil && string(head) == "TAG" {
		return end - tagSize, nil
	}
	return end, err
}

// beforeAPE leaves out an APEv2 tag, which ends in a footer with its size.
func (s source) beforeAPE(end int64) (int64, error) {
	const footSize, hasHeader = 32, 1 << 31
	if end < footSize {
		return end, nil
	}
	foot, err := s.at(end-footSize, footSize)
	if err != nil || string(foot[:8]) != "APETAGEX" {
		return end, err
	}
	end -= int64(binary.LittleEndian.Uint32(foot[12:]))
	if binary.LittleEndian.Uint32(foot[20:])&hasHeader != 0 {
		end -= footSize
	}
	return end, nil
}

// mp4: the sound is in "mdat".
func (s source) mp4(out hash.Hash) error {
	found := false
	err := s.boxes(0, s.size, func(kind string, start, end int64) error {
		if kind != "mdat" || end == start {
			return nil
		}
		found = true
		return s.add(out, start, end)
	})
	if err == nil && !found {
		return errBroken
	}
	return err
}

// boxHead is the size and the name of an MP4 box.
const boxHead = 8

// boxes calls fn with the name and the content of each MP4 box between
// start and end.
func (s source) boxes(start, end int64, fn func(kind string, start, end int64) error) error {
	for pos := start; pos < end; {
		if start > 0 && end-pos < boxHead {
			return nil // zeros may end a box that holds others
		}
		head, err := s.at(pos, boxHead)
		if err != nil {
			return err
		}
		from, length := pos+boxHead, int64(binary.BigEndian.Uint32(head))
		switch length {
		case 0: // to the end
			length = end - pos
		case 1: // 64 bits follow
			long, err := s.at(pos+boxHead, 8)
			if err != nil {
				return err
			}
			from, length = pos+boxHead+8, int64(binary.BigEndian.Uint64(long))
		}
		if length < from-pos || length > end-pos {
			return errBroken
		}
		if err := fn(string(head[4:]), from, pos+length); err != nil {
			return err
		}
		pos += length
	}
	return nil
}

// chunks hashes the chunk of that name.
func (s source) chunks(out hash.Hash, order binary.ByteOrder, sound string) error {
	start, length, err := s.chunk(order, sound)
	if err != nil {
		return err
	}
	return s.add(out, start, start+length)
}

// chunk finds the first chunk of one of the names in a RIFF or AIFF file:
// name and size, then the data, padded to an even size. Without one, start
// is -1.
func (s source) chunk(order binary.ByteOrder, names ...string) (start, length int64, err error) {
	const fileHead, chunkHead = 12, 8
	for pos := int64(fileHead); pos+chunkHead <= s.size; {
		head, err := s.at(pos, chunkHead)
		if err != nil {
			return 0, 0, err
		}
		length := int64(order.Uint32(head[4:]))
		if slices.Contains(names, string(head[:4])) {
			return pos + chunkHead, length, nil
		}
		pos += chunkHead + length + length%2
	}
	return -1, 0, nil
}

// asfData starts the object with the sound in a WMA file.
const asfData = "\x36\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c"

// asf: objects of a 16 byte name and a 64 bit size.
func (s source) asf(out hash.Hash) error {
	const headSize = 24
	for pos := int64(0); pos < s.size; {
		head, err := s.at(pos, headSize)
		if err != nil {
			return err
		}
		length := int64(binary.LittleEndian.Uint64(head[16:]))
		if length < headSize || length > s.size-pos {
			return errBroken
		}
		if string(head[:16]) == asfData {
			return s.add(out, pos+headSize, pos+length)
		}
		pos += length
	}
	return errBroken
}

// ogg: pages that carry packets. Packet 1 holds the tags; writing them moves
// the rest to other pages, so the packets count and not the pages.
func (s source) ogg(out hash.Hash) error {
	const headSize, tagPacket, fullSegment = 27, 1, 255
	const flagEnd = 4

	in := bufio.NewReader(io.NewSectionReader(s.file, 0, s.size))
	packet, ended := 0, false
	for {
		var head [headSize]byte
		_, err := io.ReadFull(in, head[:])
		if err == io.EOF && ended {
			return nil
		}
		if err != nil || string(head[:4]) != "OggS" {
			return errBroken
		}
		ended = head[5]&flagEnd != 0

		sizes := make([]byte, head[26])
		if _, err := io.ReadFull(in, sizes); err != nil {
			return errBroken
		}
		for _, size := range sizes {
			into := io.Writer(out)
			if packet == tagPacket {
				into = io.Discard
			}
			if _, err := io.CopyN(into, in, int64(size)); err != nil {
				return errBroken
			}
			if size < fullSegment {
				packet++
			}
		}
	}
}

package scan

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kontor/internal/files"
	"kontor/internal/model"
)

// Estimated says whether the length the head of an audio file gives may be a
// guess. It is exact only where the head accounts for the whole file:
//
//	mp3         a first frame that counts frames and bytes, as large as the file
//	m4a, m4b    one file: boxes up to the end, one "ftyp" and one "moov"
//	wav, aiff   one container as large as the file
//	all others  nothing to check: what was joined to the file is not seen
func Estimated(folders files.Folders, place model.Place) (bool, error) {
	var whole func(f *os.File, start, size int64) (bool, error)
	switch strings.ToLower(filepath.Ext(place.Rel)) {
	case ".mp3":
		whole = wholeMP3
	case ".m4a", ".m4b":
		whole = oneMP4
	case ".wav", ".aif", ".aiff":
		whole = oneChunk
	default:
		return true, nil
	}

	abs, err := folders.Abs(place)
	if err != nil {
		return false, err
	}
	file, err := files.Open(abs)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	start, err := afterID3(file)
	if err != nil {
		return false, err
	}

	ok, err := whole(file, start, info.Size())
	return !ok, err
}

// wholeMP3 compares the bytes the first frame counts with those of the sound.
func wholeMP3(f *os.File, start, size int64) (bool, error) {
	data := make([]byte, 2*startSlack)
	n, err := f.ReadAt(data, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	at := firstFrame(data[:n], 0, min(n, startSlack))
	if at < 0 || frameCount(data[at:n]) <= 1 {
		return false, nil
	}
	named, ok := byteCount(data[at:n])
	if !ok {
		return false, nil
	}

	end, err := beforeTags(f, size)
	if err != nil {
		return false, err
	}
	// Some count the first frame, some do not; endSlack covers that.
	off := end - start - int64(at) - named
	return max(off, -off) <= endSlack, nil
}

// byteCount is the size of the sound as the first frame names it.
func byteCount(data []byte) (int64, bool) {
	data = data[:min(mp3Frame(data), len(data))]
	for _, name := range []string{"Xing", "Info"} {
		at := bytes.Index(data[:min(len(data), 48)], []byte(name))
		const both = 3 // the flags say that frames and bytes follow
		if at >= 0 && len(data) >= at+16 && data[at+7]&both == both {
			return int64(binary.BigEndian.Uint32(data[at+12:])), true
		}
	}
	if len(data) >= 54 && string(data[36:40]) == "VBRI" {
		return int64(binary.BigEndian.Uint32(data[46:])), true
	}
	return 0, false
}

// beforeTags is where the sound ends: before ID3v1 and APE tags.
func beforeTags(f *os.File, size int64) (int64, error) {
	const footer = 32
	tail := make([]byte, min(size, id3v1Size+footer))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil {
		return 0, err
	}
	end := size - int64(len(tail)-len(withoutID3v1(tail)))

	tail = tail[:len(withoutID3v1(tail))]
	at := len(tail) - footer
	if at < 0 || string(tail[at:at+8]) != "APETAGEX" {
		return end, nil
	}
	end -= int64(binary.LittleEndian.Uint32(tail[at+12:]))
	if binary.LittleEndian.Uint32(tail[at+20:])&(1<<31) != 0 {
		end -= footer // the head repeats the footer
	}
	return end, nil
}

// oneMP4 says whether the boxes of one file fill it.
func oneMP4(f *os.File, _, size int64) (bool, error) {
	damage, err := checkMP4(f, size)
	if err != nil || damage != model.Whole {
		return false, err
	}

	seen := map[string]int{}
	end, err := beforeTags(f, size)
	if err != nil {
		return false, err
	}
	for at := int64(0); at < end; {
		name, long, err := mp4Box(f, at, end)
		if err != nil || long < 8 {
			return false, err
		}
		seen[name]++
		at += long
	}
	return seen["ftyp"] == 1 && seen["moov"] == 1, nil
}

// oneChunk says whether the container of a WAV or AIFF is as large as the file.
func oneChunk(f *os.File, start, size int64) (bool, error) {
	head := make([]byte, 8)
	if _, err := f.ReadAt(head, start); errors.Is(err, io.EOF) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var order binary.ByteOrder = binary.LittleEndian
	if string(head[:4]) == "FORM" {
		order = binary.BigEndian
	} else if string(head[:4]) != "RIFF" {
		return false, nil
	}

	end, err := beforeTags(f, size)
	if err != nil {
		return false, err
	}
	off := end - start - 8 - int64(order.Uint32(head[4:]))
	return off >= 0 && off <= 1, nil // a byte may pad it
}

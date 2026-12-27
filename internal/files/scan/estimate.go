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

// oneMP4 says whether the head of one file tells all of its sound: its boxes
// fill it, one "ftyp" and one "moov" with one track of sound, and no
// fragments ("moof", "mvex"), whose length "moov" does not name.
func oneMP4(f *os.File, _, size int64) (bool, error) {
	damage, err := checkMP4(f, 0, size) // a tag in front leaves a guess
	if err != nil || damage != model.Whole {
		return false, err
	}
	end, err := beforeTags(f, size)
	if err != nil {
		return false, err
	}

	seen := map[string]int{}
	ok, err := eachBox(f, 0, end, func(one box) (bool, error) {
		seen[one.name]++
		if one.name != "moov" {
			return one.name != "moof", nil
		}
		return oneTrack(f, one)
	})
	return ok && seen["ftyp"] == 1 && seen["moov"] == 1, err
}

// oneTrack says whether "moov" has one track of sound and no fragments.
func oneTrack(f *os.File, moov box) (bool, error) {
	sound := 0
	ok, err := eachBox(f, moov.body, moov.end, func(one box) (bool, error) {
		if one.name != "trak" {
			return one.name != "mvex", nil
		}
		kind, err := handler(f, one)
		if kind == "soun" {
			sound++
		}
		return kind != "", err
	})
	return ok && sound == 1, err
}

// handler is what a track holds, "soun" or "text"; "" if it does not say once.
func handler(f *os.File, trak box) (string, error) {
	var kinds []string
	ok, err := eachBox(f, trak.body, trak.end, func(media box) (bool, error) {
		if media.name != "mdia" {
			return true, nil
		}
		return eachBox(f, media.body, media.end, func(one box) (bool, error) {
			const before = 8 // version, flags and a field of zeros
			if one.name != "hdlr" || one.end-one.body < before+4 {
				return one.name != "hdlr", nil
			}
			kind := make([]byte, 4)
			_, err := f.ReadAt(kind, one.body+before)
			kinds = append(kinds, string(kind))
			return true, err
		})
	})
	if !ok || len(kinds) != 1 {
		return "", err
	}
	return kinds[0], err
}

// box is a box of an MP4 file: its name, where its content begins and it ends.
type box struct {
	name      string
	body, end int64
}

// eachBox gives the boxes between two places to fn. false if fn says so or one
// does not fit in there.
func eachBox(f *os.File, from, to int64, fn func(box) (bool, error)) (bool, error) {
	for at := from; at < to; {
		name, long, err := mp4Box(f, at, to)
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		head := int64(8)
		size := make([]byte, 4)
		if _, err := f.ReadAt(size, at); err != nil {
			return false, err
		}
		if binary.BigEndian.Uint32(size) == 1 {
			head = 16 // its length follows the name
		}
		if long < head || long > to-at {
			return false, nil
		}
		if ok, err := fn(box{name: name, body: at + head, end: at + long}); !ok || err != nil {
			return false, err
		}
		at += long
	}
	return true, nil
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

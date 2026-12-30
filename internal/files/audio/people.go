package audio

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"kontor/internal/model"
)

// peopleFrames are the ID3v2 frames that hold pairs of role and person.
var peopleFrames = []string{"TIPL", "TMCL", "IPLS", "IPL"}

// roles returns the roles a file names in its ID3v2 lists of people, in
// lower case. TagLib hides such a list, and drops it on writing, if it does
// not know one of the roles. Formats without ID3v2 have none.
func roles(path string) (out []string, err error) {
	err = eachFrame(path, func(name string, data []byte) {
		if !slices.Contains(peopleFrames, name) {
			return
		}
		// Role, person, role, person ...
		for i, text := range texts(data) {
			if i%2 == 0 && text != "" {
				out = append(out, strings.ToLower(text))
			}
		}
	})
	return out, err
}

// eachFrame calls fn with every frame of the ID3v2 tag of a file, if it has one.
func eachFrame(path string, fn func(name string, data []byte)) error {
	file, err := open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}

	src := source{file: file, size: info.Size()}
	pos := int64(0)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3", ".aac":
	case ".wav":
		pos, _, err = src.chunk(binary.LittleEndian, "ID3 ", "id3 ")
	case ".aif", ".aiff":
		pos, _, err = src.chunk(binary.BigEndian, "ID3 ", "id3 ")
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if pos < 0 {
		return nil
	}
	return src.frames(pos, fn)
}

// frameLayout is how a version of ID3v2 writes the head of a frame.
type frameLayout struct {
	name, size, head int // in bytes
	bits             int // per byte of the size
}

func layout(version byte) frameLayout {
	switch version {
	case 2:
		return frameLayout{name: 3, size: 3, head: 6, bits: 8}
	case 3:
		return frameLayout{name: 4, size: 4, head: 10, bits: 8}
	default:
		return frameLayout{name: 4, size: 4, head: 10, bits: 7}
	}
}

// frames reads the ID3v2 tag at pos, if there is one.
func (s source) frames(pos int64, fn func(name string, data []byte)) error {
	const headSize, unsyncFlag, extendedFlag = 10, 0x80, 0x40
	if pos+headSize > s.size {
		return nil
	}
	head, err := s.at(pos, headSize)
	if err != nil || string(head[:3]) != "ID3" {
		return err
	}
	body, err := s.at(pos+headSize, number(head[6:], 7))
	if err != nil {
		return err
	}

	version, flags := head[3], head[5]
	if version < 4 && flags&unsyncFlag != 0 {
		body = resync(body)
	}
	if version > 2 && flags&extendedFlag != 0 && len(body) >= 4 {
		skip := number(body[:4], layout(version).bits)
		if version == 3 {
			skip += 4 // does not count itself
		}
		body = body[min(skip, len(body)):]
	}
	readFrames(body, version, fn)
	return nil
}

func readFrames(body []byte, version byte, fn func(name string, data []byte)) {
	const unsyncFlag, lengthFlag = 2, 1
	l := layout(version)

	for len(body) > l.head && body[0] != 0 {
		name, length := string(body[:l.name]), number(body[l.name:l.name+l.size], l.bits)
		if length > len(body)-l.head {
			return
		}
		data, flags := body[l.head:l.head+length], body[l.head-1]
		body = body[l.head+length:]

		if version == 4 && flags&lengthFlag != 0 && len(data) >= 4 {
			data = data[4:]
		}
		if version == 4 && flags&unsyncFlag != 0 {
			data = resync(data)
		}
		fn(name, data)
	}
}

// number reads a size of which each byte holds that many bits.
func number(data []byte, bits int) (n int) {
	for _, b := range data {
		n = n<<bits | int(b)
	}
	return n
}

// resync takes out the zeros that keep a tag from looking like sound.
func resync(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i, b := range data {
		if b == 0 && i > 0 && data[i-1] == 0xff {
			continue
		}
		out = append(out, b)
	}
	return out
}

// texts splits a text frame: one byte for the encoding, then texts with a
// zero in between.
func texts(data []byte) []string {
	const latin1, utf16Mark, utf16Big = 0, 1, 2
	if len(data) == 0 {
		return nil
	}

	encoding, data := data[0], data[1:]
	var all string
	switch encoding {
	case latin1:
		runes := make([]rune, len(data))
		for i, b := range data {
			runes[i] = rune(b)
		}
		all = string(runes)
	case utf16Mark, utf16Big:
		all = fromUTF16(data)
	default:
		all = string(data)
	}
	return strings.Split(strings.TrimRight(all, "\x00"), "\x00")
}

// fromUTF16 reads big endian unless a mark says otherwise.
func fromUTF16(data []byte) string {
	order := binary.ByteOrder(binary.BigEndian)
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xfe {
		order = binary.LittleEndian
	}
	units := make([]uint16, 0, len(data)/2)
	for ; len(data) >= 2; data = data[2:] {
		units = append(units, order.Uint16(data))
	}
	return strings.ReplaceAll(string(utf16.Decode(units)), "\ufeff", "")
}

// peopleTags maps the roles TagLib knows in ID3's lists of people to their
// tags. Any other role of TMCL is "PERFORMER:" and the role.
var peopleTags = map[string]string{
	"arranger": "ARRANGER",
	"dj-mix":   "DJMIXER",
	"engineer": "ENGINEER",
	"mix":      "MIXER",
	"producer": "PRODUCER",
}

const performer = "PERFORMER:"

// SameValues compares two tags. ID3 writes several people as one text,
// "Bob, Al", and TagLib takes that apart again: the same people.
func SameValues(name string, a, b []string) bool {
	if slices.Equal(a, b) {
		return true
	}
	isPeople := strings.HasPrefix(name, performer)
	for _, tag := range peopleTags {
		isPeople = isPeople || tag == name
	}
	return isPeople && slices.Equal(people(a), people(b))
}

func people(values []string) (out []string) {
	for person := range strings.SplitSeq(strings.Join(values, ","), ",") {
		out = append(out, strings.TrimSpace(person))
	}
	return out
}

// LostRole returns a role that the file from names and the file to, which
// got these tags, does not, or "". A role that the tags remove does not
// count.
func LostRole(from, to string, tags model.Tags) (string, error) {
	before, err := roles(from)
	if err != nil {
		return "", err
	}
	after, err := roles(to)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSound, err)
	}
	for _, role := range before {
		tag, known := peopleTags[role]
		if !known {
			tag = performer + strings.ToUpper(role)
		}
		values, changes := tags[tag]
		if removed := changes && len(values) == 0; removed || slices.Contains(after, role) {
			continue
		}
		return role, nil
	}
	return "", nil
}

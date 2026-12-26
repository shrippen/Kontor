package scan

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"kontor/internal/files"
	"kontor/internal/model"
)

// MaxText is how much of a text file is read, in bytes.
const MaxText = 1 << 20

// sharpS is "ß" in Windows-1252, and starts the letters of N'Ko in UTF-8.
const sharpS = 0xdf

// TextForm says whether a text is as other programs read it.
type TextForm string

const (
	TextUTF8  TextForm = "utf-8"
	TextOther TextForm = "other"
)

var (
	// ErrLong means a text file is longer than Kontor reads.
	ErrLong = errors.New("the text is too long")
	// ErrUnclear means nobody can say for sure what the letters of a text are.
	ErrUnclear = errors.New("the encoding of the text is not clear")
)

// Text reads a text file, such as the desc.txt of a book: UTF-8, UTF-16, or
// else Windows-1252, which holds ISO-8859-1. What is too long is cut.
func Text(folders files.Folders, place model.Place) (text string, form TextForm, err error) {
	data, err := raw(folders, place)
	if err != nil {
		return "", "", err
	}
	if len(data) > MaxText {
		data = wholeRunes(data[:MaxText])
	}
	text, form, err = decoded(data)
	return Shown(text), form, err
}

// Whole reads a text file that is to be written anew: every letter of it, or
// an error, and the hash of the file.
func Whole(folders files.Folders, place model.Place) (text, sum string, err error) {
	data, err := raw(folders, place)
	if err != nil {
		return "", "", err
	}
	if len(data) > MaxText {
		return "", "", ErrLong
	}
	text, _, err = decoded(data)
	if err == nil && !Clear(text) {
		err = ErrUnclear
	}
	return text, model.ContentSum(string(data)), err
}

// raw reads one byte more than MaxText of a longer file.
func raw(folders files.Folders, place model.Place) ([]byte, error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return nil, err
	}
	return rawAt(abs)
}

func rawAt(abs string) ([]byte, error) {
	file, err := files.Open(abs)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, MaxText+1))
}

func decoded(data []byte) (text string, form TextForm, err error) {
	form = TextUTF8
	wide := unmarked16(data)
	if wide != nil || !utf8.Valid(data) {
		form = TextOther
		old := encoding.Encoding(charmap.Windows1252)
		if wide != nil {
			old = wide
		}
		decoder := unicode.BOMOverride(old.NewDecoder())
		if data, _, err = transform.Bytes(decoder, data); err != nil {
			return "", "", err
		}
	}
	return strings.TrimPrefix(string(data), "\ufeff"), form, nil
}

// Shown is a text as the catalogue keeps it.
func Shown(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")) }

// Clear says whether a decoded text has only letters: no sign for one that was
// lost, none of the control codes Windows-1252 has no letters for, and no "Ã¼"
// that was UTF-8 between letters of the old encoding.
func Clear(text string) bool {
	old, err := charmap.Windows1252.NewEncoder().String(text)
	if err == nil && mixed([]byte(old)) {
		return false
	}
	return !strings.ContainsFunc(text, func(r rune) bool { return r == utf8.RuneError || r >= 0x7f && r < 0xa0 || r == 0 })
}

// mixed finds a file that is UTF-8 in part: read as Windows-1252, its "ü" would
// become "Ã¼". One such letter is enough. Real text of the old encoding seldom
// has two that look like one, but it may: a capital or accented letter before a
// quote or dots, "CAFÉ“" or "Hä…“". It is left out too, as a book too many left
// out does less harm than a wrong text. Only "ß" is let through, the most common
// ("groß“"): that would be a letter of N'Ko, a script of West Africa.
func mixed(data []byte) bool {
	letters, broken := false, false
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		broken = broken || r == utf8.RuneError && size == 1
		letters = letters || size > 1 && data[0] != sharpS
		data = data[size:]
	}
	return broken && letters
}

// wholeRunes drops the letter of UTF-8 the limit cut in two: "aü" may end in
// the first half of the "ü".
func wholeRunes(data []byte) []byte {
	for i := len(data) - 1; i >= max(0, len(data)-utf8.UTFMax); i-- {
		if !utf8.RuneStart(data[i]) {
			continue
		}
		if !utf8.FullRune(data[i:]) {
			return data[:i]
		}
		break
	}
	return data
}

// unmarked16 tells UTF-16 without its mark by the zeros: Latin letters have
// one in every second byte, "N\x00e\x00b\x00". Other scripts have not, and are
// taken for something else. It returns nil for that.
func unmarked16(data []byte) encoding.Encoding {
	zeros := [2]int{}
	for i := range data {
		if data[i] == 0 {
			zeros[i%2]++
		}
	}
	switch most := len(data) / 4; { // half of the even or of the odd bytes
	case !bytes.Contains(data, []byte{0}):
		return nil
	case zeros[1] > zeros[0] && zeros[1] >= most:
		return unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)
	case zeros[0] > zeros[1] && zeros[0] >= most:
		return unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)
	}
	return nil
}

// lyricsOf reads a file of lyrics for the catalogue. One that cannot be read
// is there all the same, with no text.
func lyricsOf(dir, name string) model.LyricFile {
	out := model.LyricFile{Name: name}
	data, err := rawAt(filepath.Join(dir, name))
	if err != nil {
		return out
	}
	long := len(data) > MaxText
	if long {
		data = wholeRunes(data[:MaxText])
	}
	text, _, err := decoded(data)
	if err != nil {
		return out
	}
	out.Text, out.Clear = Shown(text), !long && Clear(text)
	return out
}

// lyricExt says whether a name is that of a file of lyrics.
func lyricExt(name string) bool {
	return slices.Contains(model.LyricExts, strings.ToLower(filepath.Ext(name)))
}

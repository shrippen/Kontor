package scan

import (
	"bytes"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"kontor/internal/files"
	"kontor/internal/model"
)

// maxText is how much of a text file is read.
const maxText = 1 << 20

// TextForm says whether a text is as other programs read it.
type TextForm string

const (
	TextUTF8  TextForm = "utf-8"
	TextOther TextForm = "other"
)

// Text reads a text file, such as the desc.txt of a book: UTF-8, UTF-16, or
// else Windows-1252, which holds ISO-8859-1.
func Text(folders files.Folders, place model.Place) (text string, form TextForm, err error) {
	abs, err := folders.Abs(place)
	if err != nil {
		return "", "", err
	}
	file, err := os.Open(abs)
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxText))
	if err != nil {
		return "", "", err
	}

	if len(data) == maxText {
		data = wholeRunes(data)
	}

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
	text = strings.TrimPrefix(string(data), "\ufeff")
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), form, nil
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

package scan

import (
	"io"
	"os"
	"strings"
	"unicode/utf8"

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

// Text reads a text file, such as the desc.txt of a book: UTF-8, UTF-16 with
// its mark, or else Windows-1252, which holds ISO-8859-1.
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

	form = TextUTF8
	if !utf8.Valid(data) {
		form = TextOther
		decoder := unicode.BOMOverride(charmap.Windows1252.NewDecoder())
		if data, _, err = transform.Bytes(decoder, data); err != nil {
			return "", "", err
		}
	}
	text = strings.TrimPrefix(string(data), "\ufeff")
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), form, nil
}

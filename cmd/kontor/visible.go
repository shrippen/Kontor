package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// visible writes to out, but shows as text what names and tags of others
// could steer a terminal with: ESC comes out as `\x1b`, a turn of the
// writing direction as `\u202e`. Newlines and tabs pass, as the commands lay
// out their answers with them; oneLine takes those out of a name.
type visible struct {
	out  io.Writer
	rest []byte // the start of a letter whose end the next write brings
}

func (v *visible) Write(data []byte) (int, error) {
	text := append(v.rest, data...)
	v.rest = nil

	var shown []byte
	for len(text) > 0 {
		if !utf8.FullRune(text) {
			v.rest = slices.Clone(text)
			break
		}
		r, size := utf8.DecodeRune(text)
		switch {
		case r == utf8.RuneError && size == 1: // not UTF-8
			shown = fmt.Appendf(shown, `\x%02x`, text[0])
		case !steers(r):
			shown = append(shown, text[:size]...)
		case r < utf8.RuneSelf:
			shown = fmt.Appendf(shown, `\x%02x`, r)
		default:
			shown = fmt.Appendf(shown, `\u%04x`, r)
		}
		text = text[size:]
	}

	if _, err := v.out.Write(shown); err != nil {
		return 0, err
	}
	return len(data), nil
}

// flush shows a letter that never got its end.
func (v *visible) flush() error {
	var shown []byte
	for _, b := range v.rest {
		shown = fmt.Appendf(shown, `\x%02x`, b)
	}
	v.rest = nil
	_, err := v.out.Write(shown)
	return err
}

// steers says whether a terminal obeys r or reorders the text around it:
// controls (C0, DEL, C1), the embeddings, overrides and isolates of the
// writing direction, and the separators of lines and paragraphs, at which
// e.g. Python's splitlines breaks.
func steers(r rune) bool {
	if r == '\n' || r == '\t' {
		return false
	}
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069'
}

// lineBreaks would let a name forge a line or a column.
var lineBreaks = strings.NewReplacer("\n", `\n`, "\t", `\t`)

// oneLine is a name of others as it may stand in a line of an answer.
func oneLine(name string) string { return lineBreaks.Replace(name) }

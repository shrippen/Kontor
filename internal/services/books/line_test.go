package books

import (
	"strings"
	"testing"
)

// A line of Audible is trimmed and cut without a mark. Control signs stay for
// model.Book.Clean, invisible ones go.
func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"  a  b\x00\nc  ":                  "a  b\x00\nc",
		"a\u200bb\xff":                     "ab",
		strings.Repeat("x", maxLine+1):     strings.Repeat("x", maxLine),
		" " + strings.Repeat("y", maxLine): strings.Repeat("y", maxLine),
	} {
		if got := line(in); got != want {
			t.Errorf("%+q: %+q", in, got)
		}
	}
}

package waiting

import (
	"strings"
	"testing"

	"kontor/internal/model"
)

// A value of Discogs or VGMdb has single blanks and is cut without a mark.
// Control signs that are no blank stay, as do invisible ones.
func TestCleanValue(t *testing.T) {
	for in, want := range map[string]string{
		"  a \n\t b  ":                 "a b",
		"a\x00b\u200bc\xff":            "a\x00b\u200bc",
		strings.Repeat("x", maxText+1): strings.Repeat("x", maxText),
	} {
		d := model.Draft{Title: in}
		if clean(&d); d.Title != want {
			t.Errorf("%+q: %+q", in, d.Title)
		}
	}
}

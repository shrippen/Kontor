package fetch

import (
	"strings"
	"testing"

	"kontor/internal/model"
)

// What a plugin says is shown with a blank for each control sign, neither
// trimmed nor joined, and "…" where it is cut. Invisible signs go.
func TestShort(t *testing.T) {
	for in, want := range map[string]string{
		" a\n\nb\x00 ":                  " a  b  ",
		"a\u200bb\xff":                  "ab",
		"Fog\u202e\u200b":               "Fog",
		"\u200b\u200d":                  "",
		strings.Repeat("x", maxShown):   strings.Repeat("x", maxShown),
		strings.Repeat("x", maxShown+1): strings.Repeat("x", maxShown-1) + "…",
	} {
		if got := short(in); got != want {
			t.Errorf("%+q: %+q", in, got)
		}
	}
}

// In a folder name control signs leave no blank, and no dot or blank is in
// front. Invisible signs go, and nothing is cut here.
func TestFolderNameSigns(t *testing.T) {
	s := &Service{name: func(artist, title, end string) string { return artist + "|" + title + end }}
	long := strings.Repeat("x", 2*maxShown)

	for in, want := range map[string]string{
		" . a\x00\nb  c ": "ab  c",
		"a\u200bb":        "ab",
		"\u200b.a\u202e":  "a",
		"a\xffb":          "a\ufffdb",
		long:              long,
	} {
		if got := s.folderName(model.Download{Artist: in, Title: "T"}, ""); got != want+"|T" {
			t.Errorf("%+q: %+q", in, got)
		}
	}
}

package web

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

func TestMBURL(t *testing.T) {
	const id = "8f2e0c1a-0000-4000-8000-000000000001"
	for kind, want := range map[mbKind]string{
		mbArtist:    "https://musicbrainz.org/artist/" + id,
		mbRelease:   "https://musicbrainz.org/release/" + id,
		mbGroup:     "https://musicbrainz.org/release-group/" + id,
		mbRecording: "https://musicbrainz.org/recording/" + id,
	} {
		if got := mbURL(kind, id); got != want {
			t.Errorf("%s: %s, want %s", kind, got, want)
		}
	}
}

// The templates write the kind as text: a typo would be a dead link.
func TestMBURLKinds(t *testing.T) {
	files, err := filepath.Glob("templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	written, found := regexp.MustCompile(`mbURL "([^"]*)"`), 0
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range written.FindAllStringSubmatch(string(text), -1) {
			found++
			if !slices.Contains([]mbKind{mbArtist, mbRelease, mbGroup, mbRecording}, mbKind(m[1])) {
				t.Errorf("%s: no kind %q", file, m[1])
			}
		}
	}
	if found == 0 {
		t.Error("no address found in the templates")
	}
}

package wrkit

import (
	"os"
	"testing"
)

// An enhanced CD carries a video and a data track besides the music;
// neither is a file in the folder, so neither is a track, as in wrtag.
func TestParseReleaseSkipsVideo(t *testing.T) {
	data, err := os.ReadFile("testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	release, err := ParseRelease(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, track := range release.Tracks {
		if title := Get(track.Tags, "TITLE"); title == "The Video" || title == "[data track]" {
			t.Errorf("track %q proposed", title)
		}
	}
}

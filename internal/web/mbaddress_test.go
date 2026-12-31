package web

import "testing"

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

package wrkit

import (
	"os"
	"strings"
	"testing"

	"kontor/internal/model"
)

// Similarity scores a folder's tags against a release as wrtag does:
// 100 when they agree, less for each letter that differs.
func TestSimilarity(t *testing.T) {
	release, same := taggedAs(t)
	if score := Similarity(same, release); score != 100 {
		t.Errorf("same tags: %v", score)
	}

	other := append([]model.Tags{}, same...)
	other[0] = model.Tags{}
	for k, v := range same[0] {
		other[0][k] = v
	}
	other[0]["TITLE"] = []string{Get(same[0], "TITLE") + "x"}
	if score := Similarity(other, release); score >= 100 || score < 90 {
		t.Errorf("one title spelled otherwise: %v", score)
	}

	// What lowers it is named; case and signs do not, as for the score.
	if got := Differs(same, release); got != (model.Unlike{}) {
		t.Errorf("same tags differ: %+v", got)
	}
	if got := Differs(other, release); got != (model.Unlike{Tracks: 1}) {
		t.Errorf("one title: %+v", got)
	}
	album := append([]model.Tags{}, same...)
	album[0] = model.Tags{"ALBUM": {"Something else"}, "TITLE": {strings.ToUpper(Get(same[0], "TITLE")) + "!"}, "ARTIST": same[0]["ARTIST"]}
	if got := Differs(album, release); got != (model.Unlike{Album: true}) {
		t.Errorf("another album: %+v", got)
	}

	// A track the folder lacks counts for nothing, as in wrtag.
	if score := Similarity(same[:1], release); score != 100 {
		t.Errorf("missing track: %v", score)
	}
	if score := Similarity(nil, release); score != 0 {
		t.Errorf("no files: %v", score)
	}
	if score := Similarity(same, model.Release{Tracks: release.Tracks}); score != 0 {
		t.Errorf("no answer from the service: %v", score)
	}
}

// Another artist at a track is not another title.
func TestDiffersByArtist(t *testing.T) {
	release, same := taggedAs(t)
	artist := append([]model.Tags{}, same...)
	artist[0] = model.Tags{"TITLE": same[0]["TITLE"], "ARTIST": {"Somebody else"}}
	if got := Differs(artist, release); got.Tracks != 0 || got.TrackArtists != 1 {
		t.Errorf("another artist at one title: %+v", got)
	}
}

// taggedAs is a release and a folder as Kontor would tag it, e.g. "Ann – Harbour".
func taggedAs(t *testing.T) (model.Release, []model.Tags) {
	t.Helper()
	data, err := os.ReadFile("testdata/enhanced.json")
	if err != nil {
		t.Fatal(err)
	}
	release, err := ParseRelease(data)
	if err != nil {
		t.Fatal(err)
	}
	same := make([]model.Tags, len(release.Tracks))
	for i, track := range release.Tracks {
		same[i] = model.Tags{}
		for k, v := range track.Tags {
			same[i][k] = v
		}
	}
	return release, same
}

// A title or an artist the files lack lowers the score too.
func TestDiffersByLack(t *testing.T) {
	release, same := taggedAs(t)
	lacking := append([]model.Tags{}, same...)
	lacking[0] = model.Tags{"ARTIST": same[0]["ARTIST"]}
	lacking[1] = model.Tags{"TITLE": same[1]["TITLE"]}
	if got := Differs(lacking, release); got != (model.Unlike{Lacking: 2}) {
		t.Errorf("no title and no artist: %+v", got)
	}
}

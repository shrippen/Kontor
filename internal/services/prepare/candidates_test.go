package prepare

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/testkit"
	"kontor/internal/wrkit"
)

// A hit of a search names its artist both ways, as an import writes it and as
// credited: the library may have the album under either (E-10).
func TestCompletedNames(t *testing.T) {
	written := model.Tags{model.TagReleaseID: {"new"}, model.TagAlbum: {"Sea"}, model.TagAlbumArtist: {"Joe Hisaishi"}, model.TagAlbumArtistCredit: {"久石譲"}}
	tagged := model.Release{Tracks: []model.ReleaseTrack{{Tags: written}}}

	// Also when the release credits the English name already, so the tags
	// written no longer name the original.
	release, err := wrkit.ParseRelease([]byte(`{"id":"new","title":"Sea","artist-credit":[{"name":"Joe Hisaishi",
		"artist":{"id":"joe","name":"久石譲","aliases":[{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}}],
		"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		known   model.Candidate
		release model.Release
		artist  string
		other   string
	}{
		"searched":      {model.Candidate{Artist: "久石譲"}, tagged, "久石譲", "Joe Hisaishi"},
		"by its source": {model.Candidate{}, tagged, "Joe Hisaishi", "久石譲"},
		"in English":    {model.Candidate{Artist: "Joe Hisaishi"}, wrkit.NamedArtists(release, settings.DefaultArtistLanguage()), "Joe Hisaishi", "久石譲"},
	} {
		got := completed(c.known, c.release)
		if got.Artist != c.artist || got.OtherArtist != c.other || got.Tracks != 1 {
			t.Errorf("%s: %q, %q, %d tracks", name, got.Artist, got.OtherArtist, got.Tracks)
		}
	}
}

// A release the names find too is offered once, with what the search tells.
// The release the page names comes first among equals.
func TestSourceTwin(t *testing.T) {
	const linked = "11111111-2222-3333-4444-555555555555"
	answers := map[string]string{
		"/url":     `{"urls":[{"relations":[{"release":{"id":"` + linked + `","title":"Fog"}},{"release":{"id":"other","title":"Fog"}}]}]}`,
		"/release": `{"releases":[{"id":"` + linked + `","title":"Fog","track-count":7},{"id":"third","title":"Fog"}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		_, _ = out.Write([]byte(answers[in.URL.Path]))
	}))
	defer srv.Close()

	p := &Planner{mb: testkit.Unpaced(musicbrainz.New(srv.URL, "test"))}
	got, err := p.candidates(context.Background(), "prepare/Fog", "https://ann.bandcamp.com/album/fog", nil, model.Query{Artist: "Ann", Album: "Fog"}, AskAnew)
	if err != nil || len(got) != 3 || got[0].Tracks != 7 || got[1].ReleaseID != "other" {
		t.Errorf("%+v %v", got, err)
	}
}

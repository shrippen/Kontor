package wrkit

import (
	"testing"

	"kontor/internal/model"
)

// An artist in another script gets the English name everywhere, also as the
// composer; the credit, Latin names and artists without an English one stay,
// as do tags from elsewhere.
func TestEnglishArtists(t *testing.T) {
	const joe = `{"id":"joe","name":"久石譲","aliases":[{"locale":"en","name":"Joe"},{"locale":"en","primary":true,"name":"Joe Hisaishi"}]}`
	const source = `{"id":"r","title":"千","artist-credit":[{"name":"久石譲","joinphrase":" & ","artist":` + joe + `},
			{"name":"James Brown","artist":{"id":"jb","name":"James Brown","aliases":[{"locale":"en","primary":true,"name":"James Joseph Brown"}]}}],
		"media":[{"pregap":{"title":"Zero","artist-credit":[{"name":"久石譲","artist":` + joe + `}]},
			"tracks":[{"position":1,"title":"One","artist-credit":[{"name":"林","artist":{"id":"lin","name":"林","aliases":[{"locale":"ja","name":"Hayashi"}]}}],
				"recording":{"relations":[{"type":"producer","artist":{"id":"joe","name":"久石譲"}},
					{"type":"performance","work":{"id":"w","title":"W","relations":[{"type":"composer","artist":{"id":"joe","name":"久石譲"}}]}}]}}]}]}`
	release, err := ParseRelease([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	release.Tracks[1].Tags["LINK"] = []string{"x"}
	got := EnglishArtists(release)

	for _, want := range []struct {
		track     int
		tag, name string
	}{
		{0, model.TagArtist, "Joe Hisaishi"},
		{1, model.TagAlbumArtist, "Joe Hisaishi & James Brown"},
		{1, "ALBUMARTIST_CREDIT", "久石譲 & James Brown"},
		{1, model.TagArtist, "林"},
		{1, "PRODUCER", "Joe Hisaishi"},
		{1, "COMPOSER", "Joe Hisaishi"},
		{1, model.TagAlbum, "千"},
		{1, "LINK", "x"},
	} {
		if is := Get(got.Tracks[want.track].Tags, want.tag); is != want.name {
			t.Errorf("track %d, %s: %q, want %q", want.track, want.tag, is, want.name)
		}
	}
	if is := Get(release.Tracks[1].Tags, model.TagAlbumArtist); is != "久石譲 & James Brown" {
		t.Errorf("the release given was changed: %q", is)
	}
}

// A legal name is not the English name: an artist with no other keeps the
// original one, even where the legal name leads the aliases.
func TestEnglishArtistsLegalName(t *testing.T) {
	const source = `{"id":"r","title":"夜","artist-credit":[{"name":"月影","joinphrase":" & ","artist":{"id":"t","name":"月影",
			"aliases":[{"locale":"en","type":"Legal name","primary":true,"name":"Taro Tsukimura"}]}},
			{"name":"星屑","artist":{"id":"h","name":"星屑","aliases":[{"locale":"en","type":"Legal name","primary":true,"name":"Hanako Hoshida"},
			{"locale":"en","type":"Artist name","name":"Stardust"}]}}],
		"media":[{"tracks":[{"position":1,"title":"One"}]}]}`
	release, err := ParseRelease([]byte(source))
	if err != nil {
		t.Fatal(err)
	}

	got := EnglishArtists(release)

	const want = "月影 & Stardust"
	if is := Get(got.Tracks[0].Tags, model.TagAlbumArtist); is != want {
		t.Errorf("%q, want %q", is, want)
	}
}

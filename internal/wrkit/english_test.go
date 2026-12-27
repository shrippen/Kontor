package wrkit

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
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
	got := NamedArtists(release, settings.DefaultArtistLanguage())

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

	got := NamedArtists(release, settings.DefaultArtistLanguage())

	const want = "月影 & Stardust"
	if is := Get(got.Tracks[0].Tags, model.TagAlbumArtist); is != want {
		t.Errorf("%q, want %q", is, want)
	}
}

// The name an artist gets goes by the country MusicBrainz has for them.
func TestNamedArtistsByCountry(t *testing.T) {
	own := settings.DefaultArtistLanguage()
	own.Countries["JP"] = model.NamesOriginal
	for name, c := range map[string]struct {
		artist, english, country, want string
		rules                          settings.ArtistLanguage
	}{
		"German stays":             {"Die Ärzte", "The Doctors", "DE", "Die Ärzte", settings.DefaultArtistLanguage()},
		"Czech, Latin":             {"Česká filharmonie", "Czech Philharmonic", "CZ", "Czech Philharmonic", settings.DefaultArtistLanguage()},
		"Japanese, other script":   {"久石譲", "Joe Hisaishi", "JP", "Joe Hisaishi", settings.DefaultArtistLanguage()},
		"American, Latin stays":    {"James Brown", "James Joseph Brown", "US", "James Brown", settings.DefaultArtistLanguage()},
		"no country, Latin stays":  {"Die Ärzte", "The Doctors", "", "Die Ärzte", settings.DefaultArtistLanguage()},
		"no country, other script": {"久石譲", "Joe Hisaishi", "", "Joe Hisaishi", settings.DefaultArtistLanguage()},
		"the owner's country":      {"久石譲", "Joe Hisaishi", "JP", "久石譲", own},
		"rules that are not set":   {"久石譲", "Joe Hisaishi", "JP", "久石譲", settings.ArtistLanguage{}},
		"German in another script": {"Мария", "Maria", "DE", "Мария", settings.DefaultArtistLanguage()},
	} {
		country := ""
		if c.country != "" {
			country = `,"country":"` + c.country + `"`
		}
		credit := `[{"name":"` + c.artist + `","artist":{"id":"a","name":"` + c.artist + `"` + country + `,
			"aliases":[{"locale":"en","type":"Artist name","primary":true,"name":"` + c.english + `"}]}}]`
		release, err := ParseRelease([]byte(`{"id":"r","artist-credit":` + credit + `,"media":[{"tracks":[{"position":1,"title":"One","artist-credit":` + credit + `}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		got := NamedArtists(release, c.rules).Tracks[0].Tags
		for _, tag := range []string{model.TagAlbumArtist, model.TagArtist} {
			if is := Get(got, tag); is != c.want {
				t.Errorf("%s, %s: %q, want %q", name, tag, is, c.want)
			}
		}
	}
}

// For a Latin name only the English primary artist name counts.
func TestNamedArtistsAlias(t *testing.T) {
	for name, alias := range map[string]string{
		"not primary": `{"locale":"en","type":"Artist name","name":"Other"}`,
		"legal name":  `{"locale":"en","type":"Legal name","primary":true,"name":"Other"}`,
		"no type":     `{"locale":"en","primary":true,"name":"Other"}`,
		"ended":       `{"locale":"en","type":"Artist name","primary":true,"ended":true,"name":"Other"}`,
		"German":      `{"locale":"de","type":"Artist name","primary":true,"name":"Other"}`,
	} {
		release, err := ParseRelease([]byte(`{"id":"r","artist-credit":[{"name":"Čech","artist":{"id":"a","name":"Čech","country":"CZ","aliases":[` + alias + `]}}],
			"media":[{"tracks":[{"position":1,"title":"One"}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if is := Get(NamedArtists(release, settings.DefaultArtistLanguage()).Tracks[0].Tags, model.TagAlbumArtist); is != "Čech" {
			t.Errorf("%s: %q", name, is)
		}
	}
}

// An album tagged with the original names is completed with them, its guests
// too.
func TestNamedAsThereGuests(t *testing.T) {
	credit := func(id, name, english string) string {
		return `[{"name":"` + name + `","artist":{"id":"` + id + `","name":"` + name + `","country":"JP","aliases":[{"locale":"en","primary":true,"name":"` + english + `"}]}}]`
	}
	release, err := ParseRelease([]byte(`{"id":"r","artist-credit":` + credit("joe", "久石譲", "Joe Hisaishi") + `,
		"media":[{"tracks":[{"position":1,"title":"One","artist-credit":` + credit("mai", "麻衣", "Mai") + `}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rules := settings.DefaultArtistLanguage()

	got := NamedAsThere(NamedArtists(release, rules), "久石譲", rules)

	for tag, want := range map[string]string{model.TagAlbumArtist: "久石譲", model.TagArtist: "麻衣"} {
		if is := Get(got.Tracks[0].Tags, tag); is != want {
			t.Errorf("%s: %q, want %q", tag, is, want)
		}
	}
}

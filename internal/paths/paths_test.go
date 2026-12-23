package paths

import (
	"errors"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// example is the owner's rules, as they ship in kontor.example.yaml.
func example(t *testing.T) *Rules {
	t.Helper()
	data, err := os.ReadFile("../../kontor.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var set settings.Settings
	if err := yaml.Unmarshal(data, &set); err != nil {
		t.Fatal(err)
	}
	rules, err := New(set.Paths)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// Folder names as beets wrote them into the owner's library.
func TestTrack(t *testing.T) {
	album := func(artist, title, date, comment string) model.Tags {
		return model.Tags{"ALBUMARTIST": {artist}, "ALBUM": {title}, "DATE": {date}, "MUSICBRAINZ_ALBUMCOMMENT": {comment},
			"ARTIST": {"Singer"}, "TITLE": {"Song"}, "TRACKNUMBER": {"2/12"}, "DISCNUMBER": {"1"}}
	}
	with := func(tags model.Tags, name string, values ...string) model.Tags {
		tags[name] = values
		return tags
	}

	for _, c := range []struct {
		name string
		tags model.Tags
		want string
	}{
		{"plain", album("Die Ärzte", "Debil", "1984-10-05", ""), "Die Ärzte/[1984] Debil/01.02 - Song.flac"},
		{"separator", album("AC/DC", "Highway to Hell", "2020", "remastered"), "AC_DC/[2020] Highway to Hell [Remastered]/01.02 - Song.flac"},
		{"dot at the end", album("Pearl Jam", "Vs.", "2011", ""), "Pearl Jam/[2011] Vs_/01.02 - Song.flac"},
		{"dot before comment", album("Pearl Jam", "Vs.", "2011", "remastered/expanded edition"), "Pearl Jam/[2011] Vs. [Remastered_expanded Edition]/01.02 - Song.flac"},
		{"dots at the start", album("...And Oceans", "X", "1998", ""), "_..And Oceans/[1998] X/01.02 - Song.flac"},
		{"accents", album("Björk", "Café: où?", "1995", ""), "Bjork/[1995] Cafe_ où_/01.02 - Song.flac"},
		{"capwords", album("Various Artists", "Ghibli Piano Collection", "2012", "3CD set: 16/15/15 tracks"),
			"Various Artists/[2012] Ghibli Piano Collection [3cd Set_ 16_15_15 Tracks]/01.02 Singer - Song.flac"},
		{"no year", album("Hans Zimmer", "Black Hawk Down", "", ""), "Hans Zimmer/[0000] Black Hawk Down/01.02 - Song.flac"},
		{"various by id", with(album("V.A.", "Sampler", "1999", ""), "MUSICBRAINZ_ALBUMARTISTID", model.VariousArtistsID), "Various Artists/[1999] Sampler/01.02 Singer - Song.flac"},
		{"soundtrack", with(album("Toshihiko Sahashi", "Seed", "2002", "limited"), "RELEASETYPE", "album", "soundtrack"), "Soundtracks/[2002] Seed/01.02  Singer - Song.flac"},
		{"title ends in a dot", with(album("AC/DC", "B", "1975", ""), "TITLE", "T.N.T."), "AC_DC/[1975] B/01.02 - T.N.T_.flac"},
		{"other spelling", with(album("A", "B", "", ""), "YEAR", "2001"), "A/[2001] B/01.02 - Song.flac"},
	} {
		if c.name == "other spelling" {
			delete(c.tags, "DATE")
		}
		got, err := example(t).Track(c.tags, ".flac")
		if err != nil || got != c.want {
			t.Errorf("%s:\n got %q %v\nwant %q", c.name, got, err, c.want)
		}
	}
}

func TestTrackCutsLongNames(t *testing.T) {
	tags := model.Tags{"ALBUMARTIST": {"A"}, "ALBUM": {"B"}, "TITLE": {strings.Repeat("ä ", 200)}}
	got, err := example(t).Track(tags, ".flac")
	if err != nil {
		t.Fatal(err)
	}
	name := got[strings.LastIndex(got, "/")+1:]
	if len(name) > defaultMaxName || !strings.HasSuffix(name, ".flac") || strings.Contains(name, " .flac") {
		t.Errorf("%d bytes: %q", len(name), name)
	}
}

func TestTrackNeedsTags(t *testing.T) {
	if _, err := example(t).Track(model.Tags{"ALBUM": {"B"}, "TITLE": {"C"}}, ".flac"); !errors.Is(err, ErrTags) {
		t.Errorf("got %v", err)
	}
}

func TestOwnRules(t *testing.T) {
	tags := model.Tags{"ALBUMARTIST": {"The Band"}, "ALBUM": {"Live"}, "TITLE": {"Song"}, "TRACKNUMBER": {"7"}, "DATE": {"2001"}, "LABEL": {"Big/Small"}}
	for rule, want := range map[string]string{
		"$albumartist/$album/$track $title":                  "The Band/Live/07 Song.mp3",
		"%upper{%left{$albumartist,1}}/${album}x/$title":     "T/Livex/Song.mp3",
		"%lower{$label}/%right{$year,2}/$title":              "big_small/01/Song.mp3",
		"%if{$country,$country,no country}/$title":           "no country/Song.mp3",
		"%if{$comp,V,%if{$disc,D$disc}}/$title":              "D01/Song.mp3",
		"a $$ b $% c/%if{1,x$, y$}}/$title":                  "a $ b % c/x, y}/Song.mp3",
		"$album%aunique{albumartist album, year, []}/$title": "Live/Song.mp3",
	} {
		rules, err := New(settings.Paths{Rules: []settings.PathRule{{Path: rule}}})
		if err != nil {
			t.Errorf("%s: %v", rule, err)
			continue
		}
		if got, err := rules.Track(tags, ".mp3"); err != nil || got != want {
			t.Errorf("%s:\n got %q %v\nwant %q", rule, got, err, want)
		}
	}
}

func TestFirstRuleThatFits(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{
		{When: map[string]string{"genre": "jazz", "country": "jp"}, Path: "J/$title"},
		{When: map[string]string{"genre": "Jazz"}, Path: "Jazz/$title"},
		{Path: "Rest/$title"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for want, extra := range map[string]model.Tags{
		"J/x":    {"GENRE": {"Free Jazz"}, "RELEASECOUNTRY": {"JP"}},
		"Jazz/x": {"GENRE": {"Free Jazz"}, "RELEASECOUNTRY": {"DE"}},
		"Rest/x": {},
	} {
		extra["ALBUMARTIST"], extra["ALBUM"], extra["TITLE"] = []string{"a"}, []string{"b"}, []string{"x"}
		if got, err := rules.Track(extra, ""); err != nil || got != want {
			t.Errorf("got %q %v, want %q", got, err, want)
		}
	}
}

// A mistake in the settings must show at the start.
func TestNewRefuses(t *testing.T) {
	only := func(path string) settings.Paths {
		return settings.Paths{Rules: []settings.PathRule{{Path: path}}}
	}
	cond := settings.PathRule{When: map[string]string{"comp": "1"}, Path: "a/b"}
	for name, set := range map[string]settings.Paths{
		"no rules":         {},
		"unknown field":    only("$albun/$title"),
		"unknown function": only("%foo{$album}/$title"),
		"open function":    only("%if{$album,x/$title"),
		"open braces":      only("${album/$title"),
		"few arguments":    only("%if{$album}/$title"),
		"no folder":        only("$title"),
		"absolute":         only("/music/$title"),
		"empty folder":     only("a//$title"),
		"no default":       {Rules: []settings.PathRule{cond}},
		"default first":    {Rules: []settings.PathRule{{Path: "a/b"}, cond}},
		"unknown in when":  {Rules: []settings.PathRule{{When: map[string]string{"x": "1"}, Path: "a/b"}, {Path: "a/b"}}},
		"bad expression":   {Rules: only("a/b").Rules, Replace: []settings.Replacement{{Find: "["}}},
		"slash put in":     {Rules: only("a/b").Rules, Replace: []settings.Replacement{{Find: "x", Put: "/"}}},
		"name too long":    {Rules: only("a/b").Rules, MaxName: 250},
	} {
		if _, err := New(set); !errors.Is(err, ErrRule) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Without the replacement for leading dots an album called ".." must still
// not climb out of its folder.
func TestNoNamelessFolder(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{{Path: "$album/$label/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tags := range []model.Tags{
		{"ALBUMARTIST": {"a"}, "ALBUM": {".."}, "LABEL": {"l"}, "TITLE": {"t"}},
		{"ALBUMARTIST": {"a"}, "ALBUM": {"b"}, "TITLE": {"t"}},
	} {
		if got, err := rules.Track(tags, ".flac"); !errors.Is(err, ErrTags) {
			t.Errorf("got %q %v", got, err)
		}
	}
}

// A soundtrack beside its artist lies where the general rule puts it:
// Special names the rule it escaped and that folder.
func TestSpecial(t *testing.T) {
	rules, err := New(settings.Paths{Rules: []settings.PathRule{
		{When: map[string]string{"genre": "Jazz", "country": "jp"}, Path: "J/$album/$title"},
		{Path: "$albumartist/$album/$title"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tags := model.Tags{"ALBUMARTIST": {"Ann"}, "ALBUM": {"Fog"}, "TITLE": {"x"}, "GENRE": {"Jazz"}, "RELEASECOUNTRY": {"JP"}}
	when, general, err := rules.Special(tags, ".flac", nil, "")
	if err != nil || when != "country: jp, genre: jazz" || general != "Ann/Fog/x.flac" {
		t.Errorf("got %q %q %v", when, general, err)
	}

	tags["GENRE"] = []string{"Pop"}
	if when, general, err := rules.Special(tags, ".flac", nil, ""); err != nil || when != "" || general != "" {
		t.Errorf("general rule fits: got %q %q %v", when, general, err)
	}
}

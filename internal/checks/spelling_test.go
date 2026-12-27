package checks

import (
	"fmt"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/settings"
)

func spellings(tracks ...model.Tags) *Spellings {
	out := NewSpellings()
	for i, tags := range tracks {
		out.Add(fmt.Sprintf("album %d", i), tags)
	}
	return out
}

func written(groups []model.SpellingGroup) string {
	out := ""
	for _, g := range groups {
		for _, s := range g.Spellings {
			out += fmt.Sprintf("%s %d/%d %q|", s.Name, s.Albums, s.Tracks, s.Sort)
		}
		out += ";"
	}
	return out
}

// Case, signs, Unicode form and the artist of MusicBrainz make a group; other
// names do not.
func TestSpellingGroups(t *testing.T) {
	seen := spellings(
		model.Tags{"ARTIST": {"AC/DC"}, "ALBUMARTIST": {"AC/DC"}, "ARTISTSORT": {"AC/DC"}, "GENRE": {"Hip-Hop"}},
		model.Tags{"ARTIST": {"ac dc"}, "GENRE": {"Hip Hop"}},
		model.Tags{"ARTIST": {"ac dc"}},
		model.Tags{"ARTIST": {"Beyonce\u0301"}},
		model.Tags{"ARTIST": {"Beyoncé"}},
		model.Tags{"ARTIST": {"久石譲"}, "MUSICBRAINZ_ARTISTID": {"j"}},
		model.Tags{"ARTIST": {"Joe Hisaishi feat. Ann"}, "ARTISTS": {"Joe Hisaishi", "Ann"}, "MUSICBRAINZ_ARTISTID": {"j", "a"}},
		model.Tags{"ARTIST": {"Alone"}},
	)
	got := written(seen.Groups(model.NameArtist))
	const all = `ac dc 2/2 ""|AC/DC 1/1 "AC/DC"|;Beyonce` + "\u0301" + ` 1/1 ""|Beyoncé 1/1 ""|;Joe Hisaishi 1/1 ""|久石譲 1/1 ""|;`
	if got != all {
		t.Errorf("artists:\n%s\nwant\n%s", got, all)
	}
	if got := written(seen.Groups(model.NameGenre)); got != `Hip Hop 1/1 ""|Hip-Hop 1/1 ""|;` {
		t.Error("genres:", got)
	}
}

func TestProposed(t *testing.T) {
	group := model.SpellingGroup{Kind: model.NameArtist, IDs: []string{"j"},
		Spellings: []model.Spelling{{Name: "久石譲", Albums: 9}, {Name: "Joe Hisaishi", Albums: 1}}}
	rules, off := settings.DefaultArtistLanguage(), settings.ArtistLanguage{}
	other := map[string]model.ArtistChoice{"j": {Name: "久石譲", Named: "Hisaishi Joe", Rule: model.NamesScript}}
	kept := map[string]model.ArtistChoice{"j": {Name: "久石譲", Named: "久石譲", Country: "JP", Rule: model.NamesOriginal}}
	for name, one := range map[string]struct {
		chosen map[string]model.ArtistChoice
		rules  settings.ArtistLanguage
		want   string
	}{
		"from the files":     {nil, rules, "Joe Hisaishi"},
		"from MusicBrainz":   {other, rules, "Hisaishi Joe"},
		"country keeps it":   {kept, rules, "久石譲"},
		"rules never rename": {other, off, "久石譲"},
	} {
		if got := Proposed(group, one.chosen, one.rules); got != one.want {
			t.Errorf("%s: %s, want %s", name, got, one.want)
		}
	}
}

// Only the old names change: joined credits keep their words, other tags and
// credits stay, the sort name follows where it is clear.
func TestRespell(t *testing.T) {
	rename := Rename{Kind: model.NameArtist, From: []string{"ann"}, To: "Ann", Sort: "Ann, A."}
	for _, one := range []struct{ tags, want model.Tags }{
		{model.Tags{"ARTIST": {"ann"}, "ARTISTSORT": {"ann"}, "ARTIST_CREDIT": {"ann"}, "TITLE": {"ann"}},
			model.Tags{"ARTIST": {"Ann"}, "ARTISTSORT": {"Ann, A."}}},
		{model.Tags{"ARTIST": {"ann feat. Annie, ann"}, "ARTISTS": {"ann", "Annie"}, "ARTISTSORT": {"x"}},
			model.Tags{"ARTIST": {"Ann feat. Annie, Ann"}, "ARTISTS": {"Ann", "Annie"}}},
		// "ann" is part of another name here: the joined text is left alone.
		{model.Tags{"ARTIST": {"ann & ann b"}, "ARTISTS": {"ann", "ann b"}}, model.Tags{"ARTISTS": {"Ann", "ann b"}}},
		// Without the list nothing says what a joined text holds.
		{model.Tags{"ARTIST": {"ann feat. Bo"}}, model.Tags{}},
		{model.Tags{"ALBUM_ARTIST": {"ann"}}, model.Tags{"ALBUM_ARTIST": {"Ann"}}},
		{model.Tags{"ARTIST": {"ann", "Bo"}}, model.Tags{"ARTIST": {"Ann", "Bo"}}},
	} {
		if got := Respell(one.tags, rename); fmt.Sprint(got) != fmt.Sprint(one.want) {
			t.Errorf("%v: %v, want %v", one.tags, got, one.want)
		}
	}

	// No one sort name for the chosen spelling: those there stay.
	bare := Rename{Kind: model.NameArtist, From: []string{"ann"}, To: "Ann"}
	if got := Respell(model.Tags{"ARTIST": {"ann"}, "ARTISTSORT": {"x"}}, bare); fmt.Sprint(got) != "map[ARTIST:[Ann]]" {
		t.Error("sort name:", got)
	}

	genre := Rename{Kind: model.NameGenre, From: []string{"Hip Hop"}, To: "Hip-Hop"}
	got := Respell(model.Tags{"GENRE": {"Hip Hop", "Hip-Hop", "Pop"}, "ARTIST": {"Hip Hop"}}, genre)
	if fmt.Sprint(got) != "map[GENRE:[Hip-Hop Pop]]" {
		t.Error("genre:", got)
	}
}

// A text that has the new name already is not given it twice.
func TestRespellWithin(t *testing.T) {
	rename := Rename{Kind: model.NameArtist, From: []string{"Beatles"}, To: "The Beatles"}
	for text, want := range map[string]string{
		"The Beatles":           "",
		"the Beatles":           "The Beatles",
		"Beatles & The Beatles": "The Beatles & The Beatles",
	} {
		got := Respell(model.Tags{"ALBUMARTIST": {text}, "ALBUMARTISTS": {"Beatles"}}, rename)
		if out := strings.Join(got["ALBUMARTIST"], ","); out != want {
			t.Errorf("%q: %q, want %q", text, out, want)
		}
	}
}

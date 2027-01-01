package settings

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
)

const artistFolders = "inbox: /a/in\nlibrary: /a/lib\ntrash: /a/trash\n"

// Without a line in kontor.yaml the preset counts; what a section leaves out is
// of the preset too, its countries replace the preset's.
func TestLoadArtistLanguage(t *testing.T) {
	preset := DefaultArtistLanguage()
	for text, want := range map[string]ArtistLanguage{
		"":                                     preset,
		"artist_language:\n":                   preset,
		"artist_language: {default: script}\n": {Default: model.NamesScript, Unknown: preset.Unknown, Countries: preset.Countries},
		"artist_language: {unknown: en, countries: {no: original, JP: script}}\n": {Default: model.NamesEnglish, Unknown: model.NamesEnglish,
			Countries: map[string]model.ArtistNames{"NO": model.NamesOriginal, "JP": model.NamesScript}},
		"artist_language: {countries: {}}\n": {Default: model.NamesEnglish, Unknown: model.NamesScript, Countries: map[string]model.ArtistNames{}},
	} {
		set, err := load(t, artistFolders+text)
		if err != nil || !reflect.DeepEqual(set.ArtistLanguage, want) {
			t.Errorf("%q: %+v %v, want %+v", text, set.ArtistLanguage, err, want)
		}
	}
}

// Wrong values are refused; the old single value says what to write instead.
func TestLoadArtistLanguageWrong(t *testing.T) {
	for text, why := range map[string]string{
		"artist_language: en\n":                            "{default: script, unknown: script, countries: {}}",
		"artist_language: original\n":                      "{default: original, unknown: original, countries: {}}",
		"artist_language: {default: de}\n":                 "default",
		"artist_language: {countries: {DE: nein}}\n":       "countries: DE",
		"artist_language: {countries: {UK: script}}\n":     `"UK"`,
		"artist_language: {countries: {DEU: script}}\n":    `"DEU"`,
		"artist_language: {countries: {de: en, DE: en}}\n": "twice",
		"artist_language: {defualt: en}\n":                 "defualt",
	} {
		if _, err := load(t, artistFolders+text); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q: %v, want %q", text, err, why)
		}
	}
}

// The page writes the section back as it reads it, also where there was none.
func TestSaveArtistSection(t *testing.T) {
	dir := config(t, head+old)
	section, err := readOf(dir, ArtistsKey)
	if err != nil || section.Text != "" {
		t.Fatalf("%q %v", section.Text, err)
	}
	text, err := DefaultArtistLanguage().Text()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveOf(dir, ArtistsKey, text, section.Stamp, time.Now()); err != nil {
		t.Fatal(err)
	}
	section, err = readOf(dir, ArtistsKey)
	if err != nil || section.Text != text || !reflect.DeepEqual(section.Artists, DefaultArtistLanguage()) {
		t.Errorf("%q %+v %v", section.Text, section.Artists, err)
	}
	if err := saveOf(dir, ArtistsKey, "default: original\n", section.Stamp, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if section, err = readOf(dir, ArtistsKey); err != nil || section.Artists.Default != model.NamesOriginal {
		t.Errorf("without the line: %+v %v", section, err)
	}
}

// MusicBrainz has states that are no more too; the GDR is German speaking.
func TestLoadFormerStates(t *testing.T) {
	set, err := load(t, artistFolders)
	if err != nil || set.ArtistLanguage.For("XG") != model.NamesOriginal {
		t.Errorf("XG: %v %v", set.ArtistLanguage.For("XG"), err)
	}
	for _, code := range []string{"XG", "XC", "SU", "YU", "CS"} {
		if _, err := load(t, artistFolders+"artist_language: {countries: {"+code+": original}}\n"); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
}

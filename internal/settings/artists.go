package settings

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"golang.org/x/text/language"

	"kontor/internal/model"
)

// ArtistLanguage says which name an artist gets, by the country MusicBrainz
// has for them:
//
//	artist_language:
//	  default: en       # any other country
//	  unknown: script   # MusicBrainz names none
//	  countries: {DE: original, US: script}
type ArtistLanguage struct {
	Default model.ArtistNames `yaml:"default"`
	Unknown model.ArtistNames `yaml:"unknown"`
	// Countries are keyed by two-letter codes, in capitals once read.
	Countries map[string]model.ArtistNames `yaml:"countries,flow"`
}

// DefaultArtistLanguage is what counts where kontor.yaml says nothing: German
// speaking artists keep their names; in English speaking countries an English
// "alias" of a Latin name is often a longer form only ("James Joseph Brown").
// Without a country a Latin name stays, it may be of a German artist.
func DefaultArtistLanguage() ArtistLanguage {
	out := ArtistLanguage{Default: model.NamesEnglish, Unknown: model.NamesScript, Countries: map[string]model.ArtistNames{}}
	for _, country := range []string{"DE", "AT", "CH", "XG"} {
		out.Countries[country] = model.NamesOriginal
	}
	for _, country := range []string{"US", "GB", "IE", "CA", "AU", "NZ"} {
		out.Countries[country] = model.NamesScript
	}
	return out
}

// For is the rule for an artist of this country, "" for none known.
func (a ArtistLanguage) For(country string) model.ArtistNames {
	if country == "" {
		return a.Unknown
	}
	if names, ok := a.Countries[strings.ToUpper(country)]; ok {
		return names
	}
	return a.Default
}

// Renames says whether any artist may get another name than MusicBrainz
// leads with.
func (a ArtistLanguage) Renames() bool {
	renames := func(names model.ArtistNames) bool { return names == model.NamesEnglish || names == model.NamesScript }
	return renames(a.Default) || renames(a.Unknown) || slices.ContainsFunc(slices.Collect(maps.Values(a.Countries)), renames)
}

// UnmarshalYAML reads the section: what it leaves out is as
// DefaultArtistLanguage says, "countries" replaces those as a whole. The form
// with a function keeps the decoder strict about unknown keys.
func (a *ArtistLanguage) UnmarshalYAML(unmarshal func(any) error) error {
	var old string
	if unmarshal(&old) == nil {
		return oldArtistLanguage(old)
	}

	type plain ArtistLanguage // without this method
	var given plain
	if err := unmarshal(&given); err != nil {
		return err
	}
	out := DefaultArtistLanguage()
	if given.Default != "" {
		out.Default = given.Default
	}
	if given.Unknown != "" {
		out.Unknown = given.Unknown
	}
	if given.Countries != nil {
		out.Countries = map[string]model.ArtistNames{}
	}
	for country, names := range given.Countries {
		code := strings.ToUpper(country)
		if _, twice := out.Countries[code]; twice {
			return fmt.Errorf("artist_language: countries: %s is there twice", code)
		}
		out.Countries[code] = names
	}
	*a = out
	return nil
}

// oldArtistLanguage says how to write what a single value meant.
func oldArtistLanguage(old string) error {
	now := model.NamesOriginal
	if old == string(model.NamesEnglish) {
		now = model.NamesScript
	}
	return fmt.Errorf("artist_language is a section now, not %q: leave the line out for the preset by country, "+
		"or write artist_language: {default: %s, unknown: %s, countries: {}} for what %q did", old, now, now, old)
}

// formerStates are those MusicBrainz has that are no more: the GDR,
// Czechoslovakia (XC, CS), the Soviet Union and Yugoslavia.
var formerStates = []string{"XG", "XC", "CS", "SU", "YU"}

// isCountry says whether code names a country, in capitals: "DE", not "UK".
func isCountry(code string) bool {
	if slices.Contains(formerStates, code) {
		return true
	}
	region, err := language.ParseRegion(code)
	return err == nil && len(code) == 2 && region.String() == code && region.IsCountry() && region.Canonicalize() == region
}

func (a ArtistLanguage) check() error {
	rules := map[string]model.ArtistNames{"default": a.Default, "unknown": a.Unknown}
	for _, code := range slices.Sorted(maps.Keys(a.Countries)) {
		if !isCountry(code) {
			return fmt.Errorf("artist_language: countries: %q is no two-letter country code such as DE or GB", code)
		}
		rules["countries: "+code] = a.Countries[code]
	}
	for _, key := range slices.Sorted(maps.Keys(rules)) {
		if names := rules[key]; names != model.NamesEnglish && names != model.NamesScript && names != model.NamesOriginal {
			return fmt.Errorf("artist_language: %s: %s, %s or %s, got %q", key, model.NamesEnglish, model.NamesScript, model.NamesOriginal, names)
		}
	}
	return nil
}

// ReadArtistLanguage reads the rules as they stand below "artist_language:" in
// kontor.yaml, with that line or without it, and checks them.
func ReadArtistLanguage(text string) (ArtistLanguage, error) {
	var file struct {
		Artists ArtistLanguage `yaml:"artist_language"`
	}
	var into any = &file.Artists
	if hasKey(text, artistsKey) {
		into = &file
	}
	if err := strict(text, into); err != nil && !errors.Is(err, io.EOF) {
		return ArtistLanguage{}, err
	}
	return file.Artists, file.Artists.check()
}

// Text writes the rules as they stand in kontor.yaml.
func (a ArtistLanguage) Text() (string, error) {
	return sectionText(artistsKey, a)
}

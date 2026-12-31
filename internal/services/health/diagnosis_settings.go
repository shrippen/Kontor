package health

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/settings"
)

// treatment is how much of a setting the diagnosis report tells.
type treatment int

const (
	omit   treatment = iota // nothing
	shown                   // the value: a switch, number or time
	word                    // the value if it is a known word, else "other"
	isSet                   // only "set" or "not set"
	number                  // only how many
	each                    // a list, each entry by the rules of its fields
)

type rule struct {
	how   treatment
	words []string // of word
}

// reported are the settings by the names of their fields. A field that is not
// here is not in the report; a test wants every field to be here.
var reported = map[string]rule{
	"Inbox": {how: isSet}, "Library": {how: isSet}, "Trash": {how: isSet}, "Backup": {how: isSet},
	"DatabaseCopy": {how: isSet}, "ArtistImages": {how: isSet},

	"Libraries":               {how: each},
	"Libraries.Name":          {how: omit},
	"Libraries.Kind":          {how: word, words: []string{"audiobook"}},
	"Libraries.Library":       {how: isSet},
	"Libraries.Trash":         {how: isSet},
	"Libraries.Audible":       {how: isSet},
	"Libraries.Paths.Rules":   {how: number},
	"Libraries.Paths.Replace": {how: number},
	"Libraries.Paths.MaxName": {how: shown},

	"ReadOnly": {how: shown}, "Listen": {how: isSet}, "TrustedProxies": {how: number},
	"OIDC.Issuer": {how: isSet}, "OIDC.ClientID": {how: isSet}, "OIDC.URL": {how: isSet}, "OIDC.Allowed": {how: number},

	"ScanEvery": {how: shown}, "CheckHours": {how: shown}, "Sure": {how: shown}, "QuietFor": {how: shown},
	"SearchAgain": {how: shown},

	"ArtistLanguage.Default":   {how: word, words: artistNames},
	"ArtistLanguage.Unknown":   {how: word, words: artistNames},
	"ArtistLanguage.Countries": {how: number},
	"PreferRelease.Status":     {how: number},
	"PreferRelease.Country":    {how: number},
	"PreferRelease.Format":     {how: number},
	"PreferRelease.Date":       {how: word, words: []string{string(settings.DateEarliest), string(settings.DateLatest)}},

	"Lyrics": {how: shown}, "LyricsSources": {how: word, words: lyricSources()},
	"Loudness": {how: shown}, "Tempo": {how: shown}, "Key": {how: shown}, "Genres": {how: shown},
	"Fingerprint": {how: shown}, "CheckSound": {how: shown}, "Discover": {how: shown}, "Concerts": {how: isSet}, "LoudnessTarget": {how: shown}, "Tidy": {how: shown},

	"Navidrome": {how: isSet}, "NavidromeLibrary": {how: shown},
	"MusicBrainz.URL": {how: isSet}, "MusicBrainz.PerSecond": {how: shown},
	"Report":     {how: word, words: []string{string(model.ReportDaily), string(model.ReportWeekly)}},
	"AnswersFor": {how: shown}, "MissesFor": {how: shown},

	"Paths.Rules": {how: number}, "Paths.Replace": {how: number}, "Paths.MaxName": {how: shown},
	"Tags.Keep": {how: number}, "Tags.Ignore": {how: number}, "Tags.Remove": {how: number},
	"Tags.Genres.Map": {how: number}, "Tags.Genres.Drop": {how: number},
}

var artistNames = []string{string(model.NamesEnglish), string(model.NamesScript), string(model.NamesOriginal)}

func lyricSources() (out []string) {
	for _, source := range model.LyricSources {
		out = append(out, string(source))
	}
	return out
}

// told is what the report says of a struct of settings, by the names of
// kontor.yaml. prefix is the path of v, "Libraries." for one library.
func told(v reflect.Value, prefix string) map[string]any {
	out := map[string]any{}
	for i := range v.NumField() {
		field := v.Type().Field(i)
		if !field.IsExported() {
			continue
		}
		key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		found, listed := reported[prefix+field.Name]
		switch {
		case !listed && field.Type.Kind() == reflect.Struct:
			out[key] = told(v.Field(i), prefix+field.Name+".")
		case listed && found.how != omit:
			out[key] = toldValue(v.Field(i), found, prefix+field.Name)
		}
	}
	return out
}

func toldValue(v reflect.Value, r rule, path string) any {
	switch r.how {
	case shown:
		return plain(v)
	case word:
		return words(v, r.words)
	case isSet:
		if v.IsZero() {
			return "not set"
		}
		return "set"
	case number:
		return v.Len()
	case each:
		var out []any
		for i := range v.Len() {
			out = append(out, told(v.Index(i), path+"."))
		}
		return out
	}
	return nil
}

// plain is a switch, number, time or a list of these; a string is none of them.
func plain(v reflect.Value) any {
	switch value := v.Interface().(type) {
	case time.Duration:
		return value.String()
	case []time.Duration:
		var out []string
		for _, one := range value {
			out = append(out, one.String())
		}
		return out
	case settings.Hours:
		if value.Off() {
			return "off"
		}
		clock := func(at time.Duration) string { return fmt.Sprintf("%02d:%02d", int(at.Hours()), int(at.Minutes())%60) }
		return clock(value.From) + "-" + clock(value.Till)
	}
	switch v.Kind() {
	case reflect.Bool:
		return v.Bool()
	case reflect.Int:
		return v.Int()
	case reflect.Float64:
		return v.Float()
	}
	return "other"
}

// words keeps a string, or a list of strings, as far as each is a known one.
func words(v reflect.Value, known []string) any {
	if v.Kind() != reflect.Slice {
		return oneOf(v.String(), known)
	}
	out := []string{}
	for i := range v.Len() {
		out = append(out, oneOf(v.Index(i).String(), known))
	}
	return out
}

// oneOf is value if it is known, else "other": the positive list for strings.
func oneOf[S ~string](value S, known []S) string {
	switch {
	case value == "":
		return "not set"
	case slices.Contains(known, value):
		return string(value)
	}
	return "other"
}

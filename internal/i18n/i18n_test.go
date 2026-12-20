package i18n

import (
	"maps"
	"slices"
	"testing"
)

func TestSameKeys(t *testing.T) {
	want := slices.Sorted(maps.Keys(texts[Langs[0]]))
	for _, lang := range Langs[1:] {
		if got := slices.Sorted(maps.Keys(texts[lang])); !slices.Equal(got, want) {
			t.Errorf("%s has other keys than %s", lang, Langs[0])
		}
	}
}

func TestPick(t *testing.T) {
	for header, want := range map[string]Lang{"en-GB,en;q=0.9": English, "fr, de;q=0.5": German, "": German, "fr": German} {
		if got := Pick(header); got != want {
			t.Errorf("%q: %s, want %s", header, got, want)
		}
	}
}

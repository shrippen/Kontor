package i18n

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestSameKeys(t *testing.T) {
	want := slices.Sorted(maps.Keys(texts[langs[0]]))
	for _, lang := range langs[1:] {
		if got := slices.Sorted(maps.Keys(texts[lang])); !slices.Equal(got, want) {
			t.Errorf("%s has other keys than %s", lang, langs[0])
		}
	}
}

func TestPick(t *testing.T) {
	for header, want := range map[string]Lang{"en-GB,en;q=0.9": english, "fr, de;q=0.5": German, "": German, "fr": German} {
		if got := Pick(header); got != want {
			t.Errorf("%q: %s, want %s", header, got, want)
		}
	}
}

// Requests are kept over a restart; the inbox must not say they are gone.
func TestRequestsOutliveRestart(t *testing.T) {
	for lang, gone := range map[Lang]string{German: "sind sie weg", english: "they are gone"} {
		if text := T(lang, "inbox.readonly"); strings.Contains(text, gone) {
			t.Errorf("%s: says %q", lang, gone)
		}
	}
}

// What the owner entered is a number or an address, not an "ID".
func TestNoBareID(t *testing.T) {
	for _, key := range []string{"compare.gone", "pair.bad.release"} {
		for _, lang := range []Lang{German, "en"} {
			if got := T(lang, key); strings.Contains(got, " ID") {
				t.Errorf("%s %s: %q", key, lang, got)
			}
		}
	}
}

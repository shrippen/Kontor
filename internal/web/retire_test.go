package web

import (
	"testing"

	"kontor/internal/i18n"
)

// A file of backup is named by its folder in the language of the page.
func TestOriginalsPlace(t *testing.T) {
	for lang, want := range map[i18n.Lang]string{i18n.German: "Originale/Fog/1.mp3", i18n.Lang("en"): "Originals/Fog/1.mp3"} {
		if got := placeName(lang, "backup:Fog/1.mp3"); got != want {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
}

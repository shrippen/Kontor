package wrkit

import "testing"

func TestBareAlbum(t *testing.T) {
	for album, want := range map[string]string{
		"Fog":                                    "Fog",
		"Fog (Original Soundtrack) (Remastered)": "Fog",
		"Fog [Disc 1]":                           "Fog",
		"Fog (Live) at Sea":                      "Fog (Live) at Sea",
		"[REDACTED] (Soundtrack)":                "[REDACTED]",
		"(What's the Story)":                     "(What's the Story)",
		"Fog )":                                  "Fog )",
	} {
		if got := BareAlbum(album); got != want {
			t.Errorf("%q: %q, want %q", album, got, want)
		}
	}
}

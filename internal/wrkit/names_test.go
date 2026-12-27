package wrkit

import "testing"

func TestTitleKey(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"AC/DC", "ac dc", true}, {"T.N.T.", "TNT", true}, {"+", "-", false}, {"Fog", "Fog II", false}} {
		if got := TitleKey(c.a) == TitleKey(c.b); got != c.want {
			t.Errorf("%q, %q: %v", c.a, c.b, got)
		}
	}
}

// Guests of a title are left out, other brackets stay.
func TestBareTitle(t *testing.T) {
	for title, want := range map[string]string{
		"Fog (feat. Bo)": "Fog", "Fog [ft. Bo] (Live)": "Fog (Live)", "Fog featuring Bo": "Fog",
		"A feat of arms":              "A feat of arms",
		"Fog feat. Bo (Instrumental)": "Fog (Instrumental)", "Fog ft. Bo [Remix]": "Fog [Remix]",
		"Fog featuring Bo - Live": "Fog - Live", "Fog (Live)": "Fog (Live)", "(feat. Bo)": "(feat. Bo)",
	} {
		if got := BareTitle(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

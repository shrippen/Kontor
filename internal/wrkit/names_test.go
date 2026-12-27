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

// Only guests in brackets without a dash are left out for sure; the loose
// forms leave out every guest, up to a dash or a bracket.
func TestBareTitle(t *testing.T) {
	for title, want := range map[string][3]string{
		"Fog (feat. Bo)":              {"Fog", "Fog", "Fog"},
		"Fog [ft. Bo] (Live)":         {"Fog (Live)", "Fog (Live)", "Fog (Live)"},
		"Fog (feat. Bo - Live)":       {"Fog (feat. Bo - Live)", "Fog", "Fog"},
		"Fog feat. Bo (Instrumental)": {"Fog feat. Bo (Instrumental)", "Fog (Instrumental)", "Fog (Instrumental)"},
		"Fog ft. Bo [Remix]":          {"Fog ft. Bo [Remix]", "Fog [Remix]", "Fog [Remix]"},
		"Fog featuring Bo - Live":     {"Fog featuring Bo - Live", "Fog - Live", "Fog"},
		"Fog feat. Bo – Live":         {"Fog feat. Bo – Live", "Fog – Live", "Fog"},
		"A feat of arms":              {"A feat of arms", "A feat of arms", "A feat of arms"},
		"Fog (Live)":                  {"Fog (Live)", "Fog (Live)", "Fog (Live)"},
		"(feat. Bo)":                  {"(feat. Bo)", "(feat. Bo)", "(feat. Bo)"},
	} {
		got := [3]string{BareTitle(title), LooseTitle(title, GuestToDash), LooseTitle(title, GuestToBracket)}
		if got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

// Accents aside, but not the marks of kana.
func TestFoldedKey(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"Größe", "Grosse", true}, {"Øle", "ole", true}, {"Café", "Cafe", true}, {"が", "か", false}} {
		if got := FoldedKey(c.a) == FoldedKey(c.b); got != c.want {
			t.Errorf("%q, %q: %v", c.a, c.b, got)
		}
	}
}

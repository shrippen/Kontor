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

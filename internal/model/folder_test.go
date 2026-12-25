package model

import "testing"

// One name however it is written; what is not in UTF-8 only byte by byte.
func TestAnyCase(t *testing.T) {
	for _, one := range []struct {
		a, b string
		same bool
	}{
		{"auto/H\u00f6rb\u00fccher", "AUTO/ho\u0308rbu\u0308cher", true},
		{"auto/Audiobooks", "auto/Audio books", false},
		{"auto/\xff", "auto/\xff", true},
		{"AUTO/\xff", "auto/\xff", true},
		{"auto/\xff", "auto/\xfe", false},
		{"auto/A\xff", "auto/a\xff", false},
		{"auto/\xff", "auto/\ufffd", false},
	} {
		if got := SameAnyCase(one.a, one.b); got != one.same {
			t.Errorf("SameAnyCase(%+q, %+q) = %v", one.a, one.b, got)
		}
		if got := AnyCaseForm(one.a) == AnyCaseForm(one.b); got != one.same {
			t.Errorf("AnyCaseForm of %+q and %+q: %v", one.a, one.b, got)
		}
	}
}

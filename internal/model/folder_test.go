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
		// Not put together first: the name stays as it is.
		{"auto/o\u0308\xff", "auto/\u00f6\xff", false},
		// Only the small letter has a sign of its own.
		{"auto/T\u0308", "auto/t\u0308", true},
		{"auto/T\u0308", "auto/\u1e97", true},
		{"auto/J\u030c", "auto/\u01f0", true},
		{"auto/H\u0331", "auto/h\u0331", true},
		{"auto/W\u030a", "auto/w\u030a", true},
		{"auto/I\u0307", "auto/i\u0307", true},
		// As either of the two inboxes took it before.
		{"auto/\u03bb\u03bf\u03b3\u03bf\u03c2", "auto/\u039b\u039f\u0393\u039f\u03a3", true},
		// An accent put together in one and not in the other: only NFD finds it.
		{"auto/\u03bb\u03cc\u03b3\u03bf\u03c2", "auto/\u039b\u039f\u0301\u0393\u039f\u03a3", true},
		{"auto/\u0130x", "auto/ix", true},
		{"auto/I\u0307x", "auto/ix", true},
		{"auto/\u0130\u0300", "auto/i\u0300", true},
		{"auto/\u212a", "auto/k", true},
		{"auto/\u00df", "auto/\u1e9e", true},
		{"auto/\u00df", "auto/ss", false},
		{"auto/\u00c4\u00d6\u00dc", "auto/a\u0308o\u0308u\u0308", true},
		{"auto/\u00e4", "auto/a", false},
	} {
		if got := SameAnyCase(one.a, one.b); got != one.same {
			t.Errorf("SameAnyCase(%+q, %+q) = %v", one.a, one.b, got)
		}
	}
}

// The key of a path: put together after the small letters, and odd names as
// they are.
func TestAnyCaseForm(t *testing.T) {
	for _, one := range []struct {
		a, b string
		same bool
	}{
		{"auto/H\u00f6rb\u00fccher", "AUTO/ho\u0308rbu\u0308cher", true},
		{"auto/T\u0308", "auto/\u1e97", true},
		{"AUTO/\xff", "auto/\xff", true},
		{"auto/\xff", "auto/\xfe", false},
		{"auto/o\u0308\xff", "auto/\u00f6\xff", false},
	} {
		if got := AnyCaseForm(one.a) == AnyCaseForm(one.b); got != one.same {
			t.Errorf("AnyCaseForm of %+q and %+q: %v", one.a, one.b, got)
		}
	}
}

func TestLiesBelow(t *testing.T) {
	for _, c := range []struct {
		folder, outer string
		below         bool
	}{
		{"Ann/Fog", "Ann", true},
		{"Ann/Fog/CD1", "Ann", true},
		{"Ann", "Ann/Fog", false},
		{"Ann", "Ann", false},
		{"Anna", "Ann", false},
		{"ann/Fog", "Ann", false},
		{"Ann", ".", false},
		{".", ".", false},
		{"Ann", "", false},
		{"", "", false},
		{"", "Ann", false},
		{".", "Ann", false},
		{"/etc", "", true},
	} {
		if got := LiesBelow(c.folder, c.outer); got != c.below {
			t.Errorf("LiesBelow(%q, %q) = %v", c.folder, c.outer, got)
		}
	}
}

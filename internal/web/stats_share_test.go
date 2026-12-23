package web

import "testing"

func TestOfAll(t *testing.T) {
	for _, c := range []struct {
		count, all int
		want       string
	}{{0, 0, "0"}, {60, 6600, "<1"}, {66, 6600, "1"}, {1, 2, "50"}, {2, 2, "100"}} {
		if got := ofAll(c.count, c.all); got != c.want {
			t.Errorf("%d of %d: %s, want %s", c.count, c.all, got, c.want)
		}
	}
}

package match

import "testing"

// A match shows cut to whole percent, on the page and the command line
// alike: 94.6 is not sure, so it must not read 95.
func TestPercent(t *testing.T) {
	for match, want := range map[float64]int{94.6: 94, 95: 95, 100: 100, 0.4: 0} {
		if got := Percent(match); got != want {
			t.Errorf("Percent(%v) = %d, want %d", match, got, want)
		}
	}
}

func TestSure(t *testing.T) {
	for _, c := range []struct {
		match float64
		sure  int
		want  bool
	}{{94.6, 95, false}, {95, 95, true}, {100, 95, true}, {90, 90, true}, {89.9, 90, false}, {99.9, 100, false}} {
		if got := Sure(c.match, c.sure); got != c.want {
			t.Errorf("Sure(%v, %d) = %v, want %v", c.match, c.sure, got, c.want)
		}
	}
}

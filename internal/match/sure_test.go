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
	for match, want := range map[float64]bool{94.6: false, 95: true, 100: true} {
		if got := Sure(match); got != want {
			t.Errorf("Sure(%v) = %v, want %v", match, got, want)
		}
	}
}

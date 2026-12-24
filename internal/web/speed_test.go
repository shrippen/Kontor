package web_test

import (
	"testing"
	"time"
)

// speedTries is how often a slow page is asked again, speedRest apart: other work
// on the machine delays some answers, a slow page is slow each time.
const (
	speedTries = 10
	speedRest  = 200 * time.Millisecond
)

// within checks that work ends within the budget in one of its tries. Under
// the race detector the budget grows; CI also measures without it.
func within(t *testing.T, name string, budget time.Duration, work func()) {
	t.Helper()
	budget *= raceSlowdown
	if took, ok := inTime(budget, work); !ok {
		t.Errorf("%s took %v, more than %v each time", name, took, budget)
	}
}

// inTime runs work until it ends within the budget, at most speedTries times,
// and says what each try took.
func inTime(budget time.Duration, work func()) (took []time.Duration, ok bool) {
	for range speedTries {
		start := time.Now()
		work()
		took = append(took, time.Since(start))
		if took[len(took)-1] <= budget {
			return took, true
		}
		time.Sleep(speedRest)
	}
	return took, false
}

// Other programs on the machine may slow some tries down, not the work itself.
func TestInTime(t *testing.T) {
	const budget = 10 * time.Millisecond
	slow := func() { time.Sleep(2 * budget) }
	runs := 0
	if took, ok := inTime(budget, func() {
		if runs++; runs <= 5 {
			slow()
		}
	}); !ok {
		t.Errorf("a burst of load fails: %v", took)
	}
	if took, ok := inTime(budget, slow); ok {
		t.Errorf("slow work passes: %v", took)
	}
}

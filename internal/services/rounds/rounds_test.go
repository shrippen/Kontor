package rounds

import (
	"errors"
	"slices"
	"testing"
	"time"

	"kontor/internal/repos"
)

func TestEach(t *testing.T) {
	const a, f, s, h = Answered, Failed, Skipped, Halt
	for _, c := range []struct {
		name      string
		replies   []Reply
		asked     int
		disturbed bool
	}{
		{"nothing to ask", nil, 0, false},
		{"all answered", []Reply{a, a}, 2, false},
		{"last failed", []Reply{a, f}, 2, false},
		{"only failures", []Reply{f, f}, 2, true},
		{"given up", []Reply{a, f, f, f, a}, 4, true},
		{"not in a row", []Reply{f, f, a, f, f}, 5, false},
		{"skipped ends no row", []Reply{a, f, f, s, f, a}, 5, true},
		{"skipped only", []Reply{s, s}, 2, false},
		{"halted", []Reply{a, h, a}, 2, true},
	} {
		asked := 0
		disturbed, err := Each(c.replies, func(r Reply) (Reply, error) {
			asked++
			return r, nil
		})
		if err != nil || asked != c.asked || disturbed != c.disturbed {
			t.Error(c.name, asked, disturbed, err)
		}
	}

	broken, asked := errors.New("broken"), 0
	_, err := Each([]int{1, 2}, func(int) (Reply, error) {
		asked++
		return Answered, broken
	})
	if !errors.Is(err, broken) || asked != 1 {
		t.Error(asked, err)
	}
}

func TestDue(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	tried := map[string]repos.Tried{
		"fresh":  {At: now.Add(-time.Hour), OK: true},
		"old":    {At: now.Add(-48 * time.Hour), OK: true},
		"failed": {At: now.Add(-2 * time.Hour)},
	}
	items := []string{"fresh", "failed", "new b", "old", "new a"}
	got := Due(items, func(s string) string { return s }, tried, Waits{Answered: 24 * time.Hour, Failed: time.Hour}, now)
	if want := []string{"new b", "new a", "old", "failed"}; !slices.Equal(got, want) {
		t.Error(got)
	}
}

package albumcare

import (
	"slices"
	"testing"
)

// A sample is the first five albums as listed; discs are one and stay together.
func TestSampleOf(t *testing.T) {
	plain := []string{"A/1", "A/2", "A/3", "A/4", "A/5"}
	for name, one := range map[string]struct {
		folders, want []string
		left          int
	}{
		"just a sample":   {folders: plain},
		"six":             {folders: append(slices.Clone(plain), "A/6"), want: plain, left: 1},
		"order as listed": {folders: []string{"A/6", "A/5", "A/4", "A/3", "A/2", "A/1"}, want: []string{"A/2", "A/3", "A/4", "A/5", "A/6"}, left: 1},
		"discs count once": {
			folders: []string{"A/1/CD1", "A/1/CD2", "A/2", "A/3", "A/4"},
		},
		"the discs of the fifth": {
			folders: []string{"A/1", "A/2", "A/3", "A/4", "A/5/CD1", "A/6", "A/5/CD2"},
			want:    []string{"A/1", "A/2", "A/3", "A/4", "A/5/CD1", "A/5/CD2"}, left: 1,
		},
	} {
		in, left := sampleOf(one.folders)
		var got []string
		for folder := range in {
			got = append(got, folder)
		}
		slices.Sort(got)
		if !slices.Equal(got, one.want) || left != one.left {
			t.Errorf("%s: %v and %d left, want %v and %d", name, got, left, one.want, one.left)
		}
	}
}

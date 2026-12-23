package match

import (
	"slices"
	"testing"

	"kontor/internal/model"
)

func TestExplaining(t *testing.T) {
	heard := func(pairs ...any) (out model.Heard) {
		for i := 0; i < len(pairs); i += 2 {
			out.Releases = append(out.Releases, model.HeardRelease{ID: pairs[i].(string), Score: pairs[i+1].(float64)})
		}
		return out
	}
	files := []model.Heard{
		heard("all", 0.8, "two", 0.9, "low", 0.8, "b", 0.85),
		heard("all", 0.8, "two", 0.9, "a", 0.85),
		heard("all", 0.8, "low", 0.8, "c", 0.99),
		{},
	}

	// Most files, then the higher score, then the ID; five at most.
	want := []string{"all", "two", "low", "c", "a"}
	if got := Explaining(files); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := Explaining(nil); len(got) != 0 {
		t.Errorf("%q of nothing", got)
	}
}

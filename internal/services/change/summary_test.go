package change_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// edited is an edit of files, each with what it had and gets.
func edited(files ...[2]model.Tags) []change.StepView {
	c := model.Change{Kind: model.ChangeEdit}
	for i, tags := range files {
		at := model.Place{Root: model.RootLibrary, Rel: fmt.Sprintf("A/%d.flac", i+1)}
		c.Steps = append(c.Steps, model.Step{Kind: model.StepMove, From: at}, model.Step{Kind: model.StepCopy, To: at, Before: tags[0], After: tags[1]})
	}
	steps, _ := change.Originals(change.View(c))
	return steps
}

// What is alike in all files is told once, the rest per file, and the two
// together are each change of each file.
func TestSummed(t *testing.T) {
	folk, indie := model.Tags{"GENRE": {"Folk"}}, model.Tags{"GENRE": {"Indie Folk"}}
	for name, c := range map[string]struct {
		steps         []change.StepView
		common, apart int
	}{
		"all alike":           {edited([2]model.Tags{folk, indie}, [2]model.Tags{folk, indie}, [2]model.Tags{folk, indie}), 1, 0},
		"another value was":   {edited([2]model.Tags{folk, indie}, [2]model.Tags{{"GENRE": {"Rock"}}, indie}), 0, 2},
		"another value will":  {edited([2]model.Tags{folk, indie}, [2]model.Tags{folk, {"GENRE": {"Rock"}}}), 0, 2},
		"new here, not there": {edited([2]model.Tags{nil, indie}, [2]model.Tags{folk, indie}), 0, 2},
		"one more in one": {edited([2]model.Tags{folk, indie}, [2]model.Tags{{"GENRE": {"Folk"}, "TITLE": {"a"}}, {"GENRE": {"Indie Folk"}, "TITLE": {"b"}}},
			[2]model.Tags{folk, indie}), 1, 1},
		"one lacks it":    {edited([2]model.Tags{folk, indie}, [2]model.Tags{{"TITLE": {"a"}}, {"TITLE": {"b"}}}), 0, 2},
		"two of three":    {edited([2]model.Tags{folk, indie}, [2]model.Tags{folk, indie}, [2]model.Tags{{"GENRE": {"Rock"}}, indie}), 0, 3},
		"removed":         {edited([2]model.Tags{folk, {"GENRE": nil}}, [2]model.Tags{folk, {"GENRE": nil}}), 1, 0},
		"one value, two":  {edited([2]model.Tags{folk, {"GENRE": {"a; b"}}}, [2]model.Tags{folk, {"GENRE": {"a", "b"}}}), 0, 2},
		"a single file":   {edited([2]model.Tags{folk, indie}), 0, 1},
		"nothing changes": {nil, 0, 0},
	} {
		got := change.Summed(c.steps)
		if len(got.Common) != c.common || len(got.Apart) != c.apart || len(got.Files) != len(c.steps) {
			t.Errorf("%s: %+v", name, got)
		}

		// Put together again, no change is missing, doubled or made up.
		apart := map[string][]change.TagView{}
		for _, step := range got.Apart {
			apart[step.To] = step.Tags
		}
		for i, step := range c.steps {
			told := slices.Concat(got.Common, apart[step.To])
			slices.SortFunc(told, func(a, b change.TagView) int { return strings.Compare(a.Name, b.Name) })
			if got.Files[i] != step.To || !slices.Equal(told, step.Tags) {
				t.Errorf("%s: %s told as %+v, does %+v", name, step.To, told, step.Tags)
			}
		}
	}
}

package plan

import (
	"fmt"
	"slices"
	"strings"

	"kontor/internal/model"
)

// FreeTrash gives each folder of the trash the change fills a free name. Their
// names are made from the time, so another change of that second may have
// used one: "…-inbox" is then "…-inbox-2". occupied says whether the trash
// has something of that name.
func FreeTrash(change model.Change, occupied func(model.Place) (bool, error)) (model.Change, error) {
	names := map[string]string{} // a folder of the trash and what it is called instead
	for _, step := range change.Steps {
		// What comes out of the trash lies where it lies.
		if step.To.Root != model.RootTrash || step.From.Root == model.RootTrash {
			continue
		}
		folder, _, _ := strings.Cut(step.To.Rel, "/")
		if names[folder] != "" {
			continue
		}
		name, err := freeName(folder, occupied)
		if err != nil {
			return change, err
		}
		names[folder] = name
	}

	renamed := func(place model.Place) model.Place {
		folder, rest, _ := strings.Cut(place.Rel, "/")
		if place.Root == model.RootTrash && names[folder] != "" {
			place.Rel = names[folder] + "/" + rest
		}
		return place
	}
	change.Steps = slices.Clone(change.Steps)
	for i, step := range change.Steps {
		change.Steps[i].From, change.Steps[i].To = renamed(step.From), renamed(step.To)
	}
	return change, nil
}

// freeName is folder, or else the first of folder-2, folder-3, … the trash
// does not have.
func freeName(folder string, occupied func(model.Place) (bool, error)) (string, error) {
	name := folder
	for n := 2; ; n++ {
		taken, err := occupied(model.Place{Root: model.RootTrash, Rel: name})
		if err != nil || !taken {
			return name, err
		}
		name = fmt.Sprintf("%s-%d", folder, n)
	}
}

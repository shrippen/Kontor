package apply_test

import (
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// After a crash a step is told by its files; a pipe in the place of one of
// them is not waited for.
func TestStatusPipe(t *testing.T) {
	folders := testkit.Folders(t)
	from := model.Place{Root: model.RootInbox, Rel: "A/01.flac"}
	to := model.Place{Root: model.RootLibrary, Rel: "A/01.flac"}
	tags := model.Tags{model.TagTitle: {"One"}}
	path := func(p model.Place) string { return filepath.Join(folders[p.Root], p.Rel) }
	writer := apply.New(folders, apply.Writable)

	testkit.Pipe(t, path(from))
	testkit.Audio(t, path(to), tags)
	for _, images := range []model.ImageAction{model.ImagesKeep, model.ImagesDrop} {
		testkit.Within(t, func() {
			step := model.Step{Kind: model.StepCopy, From: from, To: to, After: tags, Images: images}
			if got, err := writer.Status(step); err != nil || got != apply.Foreign {
				t.Errorf("pipe as source: %q, %v", got, err)
			}
			step.From, step.To = to, from
			if got, err := writer.Status(step); err != nil || got != apply.Foreign {
				t.Errorf("pipe as target: %q, %v", got, err)
			}
		})
	}
}

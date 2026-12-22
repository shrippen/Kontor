package repos_test

import (
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
)

// The content of a write step comes back as it went in.
func TestStepContent(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	const content = "[00:01.00]grüße\n\"quoted\"\n"
	place := model.Place{Root: model.RootLibrary, Rel: "A/One/1.lrc"}
	changes := repos.NewChanges(d)
	id, err := changes.Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "A", Folder: "A/One", State: model.StatePlanned,
		Steps: []model.Step{
			{Kind: model.StepWrite, From: place, To: place, FromSum: model.ContentSum(content), Content: content},
			{Kind: model.StepMove, From: place, To: model.Place{Root: model.RootTrash, Rel: "x"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := changes.Get(id)
	if err != nil || len(got.Steps) != 2 {
		t.Fatalf("get: %+v %v", got, err)
	}
	if got.Steps[0].Content != content || got.Steps[0].Kind != model.StepWrite {
		t.Errorf("content %q", got.Steps[0].Content)
	}
	if got.Steps[1].Content != "" {
		t.Errorf("other step has content %q", got.Steps[1].Content)
	}
}

// Whether a copy step drops the pictures comes back as it went in.
func TestStepImages(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	from := model.Place{Root: model.RootInbox, Rel: "a/1.flac"}
	to := model.Place{Root: model.RootLibrary, Rel: "A/One/1.flac"}
	changes := repos.NewChanges(d)
	id, err := changes.Add(model.Change{
		Kind: model.ChangeImport, Origin: model.OriginOwner, Title: "A", Folder: "A/One", State: model.StatePlanned,
		Steps: []model.Step{
			{Kind: model.StepCopy, From: from, To: to, Images: model.ImagesDrop},
			{Kind: model.StepCopy, From: from, To: to},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := changes.Get(id)
	if err != nil || len(got.Steps) != 2 {
		t.Fatalf("get: %+v %v", got, err)
	}
	if got.Steps[0].Images != model.ImagesDrop || got.Steps[1].Images != model.ImagesKeep {
		t.Errorf("images %q and %q", got.Steps[0].Images, got.Steps[1].Images)
	}
}

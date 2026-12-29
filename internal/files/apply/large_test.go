package apply_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// Tags are written to a file that thereby gets larger than 2 GiB, and then its
// picture goes (#390). Do itself refuses it if the sound suffered.
func TestWriteLarge(t *testing.T) {
	text := strings.Repeat("Wet and dark. ", 10_000)
	folders := testkit.Folders(t)
	from := filepath.Join(folders[model.RootInbox], "x.m4b")
	testkit.Audio(t, from, model.Tags{"TITLE": {"old"}})
	testkit.Pictures(t, from, 1)
	info, err := os.Stat(from)
	if err != nil {
		t.Fatal(err)
	}
	testkit.Grow(t, from, 1<<31-1-info.Size())

	step := model.Step{Kind: model.StepCopy, From: place(model.RootInbox, "x.m4b"), To: place(model.RootLibrary, "x.m4b"),
		After: model.Tags{"TITLE": {"Fog"}, "DESCRIPTION": {text}}, Images: model.ImagesDrop}
	if err := apply.New(folders, apply.Writable).Do(step); err != nil {
		t.Fatal(err)
	}

	to := filepath.Join(folders[model.RootLibrary], "x.m4b")
	got, err := scan.Tags(to)
	if err != nil || got["TITLE"][0] != "Fog" || got["DESCRIPTION"][0] != text {
		t.Errorf("%v, %v", got["TITLE"], err)
	}
	if left := imagesIn(t, to); left != 0 {
		t.Errorf("%d pictures left", left)
	}
}

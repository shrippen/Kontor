package apply_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// The folder of artist pictures takes pictures, directly in it, written there
// or moved to the trash and back; and it is never made.
func TestArtistFolder(t *testing.T) {
	folders := testkit.Folders(t)
	folders[model.RootArtists] = t.TempDir()
	w := apply.New(folders, apply.Writable)
	write := func(rel string) model.Step {
		at := place(model.RootArtists, rel)
		return model.Step{Kind: model.StepWrite, From: at, To: at, Content: "x", FromSum: model.ContentSum("x")}
	}
	if err := w.Do(write("a.jpg")); err != nil {
		t.Fatal(err)
	}
	there := filepath.Join(folders[model.RootArtists], "a.jpg")
	away := model.Step{Kind: model.StepMove, From: place(model.RootArtists, "a.jpg"), To: place(model.RootTrash, "t/a.jpg"), FromSum: model.ContentSum("x")}
	if err := w.Do(away); err != nil {
		t.Fatal(err)
	}
	back := away
	back.From, back.To = away.To, away.From
	if err := w.Do(back); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(there); err != nil {
		t.Fatal(err)
	}

	for name, step := range map[string]model.Step{
		"not a picture":  write("a.txt"),
		"a subfolder":    write("sub/a.jpg"),
		"into the music": {Kind: model.StepMove, From: place(model.RootArtists, "a.jpg"), To: place(model.RootLibrary, "a.jpg")},
		"a copy":         {Kind: model.StepCopy, From: place(model.RootArtists, "a.jpg"), To: place(model.RootTrash, "a.jpg")},
	} {
		if err := w.Do(step); err == nil {
			t.Errorf("%s: done", name)
		}
	}

	if err := os.RemoveAll(folders[model.RootArtists]); err != nil {
		t.Fatal(err)
	}
	if err := w.Do(write("b.jpg")); !errors.Is(err, apply.ErrFolder) {
		t.Errorf("a missing folder: %v", err)
	}
	if _, err := os.Stat(folders[model.RootArtists]); err == nil {
		t.Error("the folder was made")
	}
}

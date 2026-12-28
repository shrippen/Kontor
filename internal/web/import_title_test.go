package web_test

import (
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A new import is called by the album and artist it writes, not by the folder
// it came in.
func TestImportTitle(t *testing.T) {
	w := originOf(t, "preview/ferry_WEB", ferry)
	w.takeIn(ferryRelease)
	if _, c := w.album(); c.Title != "Night Ferry – Test Duo" {
		t.Errorf("title %q", c.Title)
	}
}

// An album the catalogue no longer has is still told by that title; an older
// import, titled by its folder, is not.
func TestImportTitleInHistory(t *testing.T) {
	d := testkit.Database(t)
	gone := func(title, folder string) model.Change {
		return model.Change{Kind: model.ChangeImport, Title: title, Folder: folder, State: model.StateApplied, Steps: []model.Step{
			{Kind: model.StepCopy, From: at(model.RootInbox, "auto/Composer/CD1/1.flac"), To: at(model.RootLibrary, folder+"/1.flac")}}}
	}
	logged(t, d, gone("Winter – Composer", "Composer/x"))
	logged(t, d, gone("Composer", "Composer/Summer"))
	server := historyOn(t, d)

	_, body := get(t, server, "/verlauf", "de")
	for _, want := range []string{"Winter – Composer eingelagert", "Summer eingelagert"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing:\n%s", want, open(body))
		}
	}
}

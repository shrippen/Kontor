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

// Taking back an older import is told as it was before: by its album's folder.
func TestImportTitleUndone(t *testing.T) {
	d := testkit.Database(t)
	took := logged(t, d, model.Change{Kind: model.ChangeImport, Title: "ann_fog_WEB", Folder: "Ann/Fog", State: model.StateUndone, Steps: []model.Step{
		{Kind: model.StepCopy, From: at(model.RootInbox, "auto/ann_fog_WEB/1.flac"), To: at(model.RootLibrary, "Ann/Fog/1.flac")}}})
	logged(t, d, model.Change{Kind: model.ChangeUndo, Undoes: took, Title: "ann_fog_WEB", Folder: "Ann/Fog", State: model.StateApplied, Steps: []model.Step{
		{Kind: model.StepMove, From: at(model.RootLibrary, "Ann/Fog/1.flac"), To: at(model.RootTrash, "x/1.flac")},
		{Kind: model.StepMove, From: at(model.RootTrash, "y/1.flac"), To: at(model.RootInbox, "auto/ann_fog_WEB/1.flac")}}})
	server := historyOn(t, d)

	_, body := get(t, server, "/verlauf", "de")
	if !strings.Contains(body, "„Fog einlagern“ rückgängig gemacht") {
		t.Errorf("by the folder of the inbox:\n%s", open(body))
	}
}

package change_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// The preview of an import that tidies refuses an M4A file that would lose a
// tag with its pictures, and names both (E-18).
func TestPreviewImportRefusesUnfit(t *testing.T) {
	w := newWorld(t)
	planned := w.imported(t, ".m4a", "new", "Artist/[2018] Album", true, model.ImagesDrop)

	// The second track gets a tag TagLib loses when it writes the file.
	place := model.Place{Root: model.RootInbox, Rel: "new/track 2.m4a"}
	path := filepath.Join(w.folders[model.RootInbox], "new", "track 2.m4a")
	if err := taglib.WriteTags(path, model.Tags{"MOOD X": {"calm"}}, 0); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copy(data[bytes.Index(data, []byte("MOOD X")):], "MOOD:2")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range planned.Steps {
		if planned.Steps[i].From == place {
			planned.Steps[i].FromSum = model.ContentSum(string(data))
		}
	}

	stored, err := w.good().Preview(planned, model.OriginOwner)
	unfit := new(change.UnfitError)
	if !errors.As(err, &unfit) || unfit.File != "track 2.m4a" || unfit.Tag != "MOOD:2" || stored.ID != 0 {
		t.Errorf("preview %d: %v", stored.ID, err)
	}
}

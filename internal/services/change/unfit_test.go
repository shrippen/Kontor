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

// The preview of an import refuses an M4A file that writing would lose a tag
// of, and names both, whether the copy gets tags, loses its pictures or both
// (E-18).
func TestPreviewImportRefusesUnfit(t *testing.T) {
	for name, c := range map[string]struct {
		images model.ImageAction
		tags   tagWrites
	}{
		"tags and pictures": {model.ImagesDrop, withTags},
		"pictures only":     {model.ImagesDrop, noTags},
		"tags only":         {model.ImagesKeep, withTags},
	} {
		t.Run(name, func(t *testing.T) { refusesUnfit(t, c.images, c.tags) })
	}
}

// tagWrites says whether the steps of a case write tags.
type tagWrites int

const (
	withTags tagWrites = iota
	noTags
)

func refusesUnfit(t *testing.T, images model.ImageAction, tags tagWrites) {
	t.Helper()
	w := newWorld(t)
	planned := w.imported(t, ".m4a", "new", "Artist/[2018] Album", true, images)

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
		if tags == noTags {
			planned.Steps[i].After = nil
		}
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

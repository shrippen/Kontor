package inbox

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// archiveStub has this picture for every release, or this failure.
type archiveStub struct {
	data []byte
	err  error
}

func (a archiveStub) Front(context.Context, string, string) ([]byte, error) { return a.data, a.err }

// The preview of an album without a cover shows the archive's and writes it as
// a file; undo takes it back with the rest (#265). Without one it says so,
// and auto is not held up.
func TestImportArchiveCover(t *testing.T) {
	cover := testkit.Cover(t)
	for name, c := range map[string]struct {
		archive archiveStub
		want    model.ArchiveAnswer
	}{
		"found": {archiveStub{data: cover}, model.ArchiveFound},
		"none":  {archiveStub{}, model.ArchiveNone},
		"down":  {archiveStub{err: errors.New("gone")}, model.ArchiveFailed},
	} {
		t.Run(name, func(t *testing.T) {
			w, _ := newEars(t)
			must(t, (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary))
			w.prep.UseArchive(c.archive, nil)
			w.files(t, "preview/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
			w.passes(t, 2)
			before := testkit.Tree(t, w.folders[model.RootInbox])
			library := testkit.Tree(t, w.folders[model.RootLibrary])

			p, err := w.Preview(context.Background(), "preview/Fer", ferry, model.OriginOwner)
			must(t, err)
			served(t, w.Service)
			row := w.rowOf(t, "preview/Fer")
			shown, err := w.PlannedCover(p.Change.ID)
			must(t, err)
			if row.Archive != c.want || !bytes.Equal(shown, c.archive.data) || (row.ArchiveSum != "") != (c.want == model.ArchiveFound) {
				t.Fatalf("row %q %q, %d bytes, want %q", row.Archive, row.ArchiveSum, len(shown), c.want)
			}

			must(t, w.changes.Apply(p.Change.ID))
			written := 0
			for _, step := range p.Change.Steps {
				if step.Kind == model.StepWrite && model.IsCover(step.To.Rel) {
					written++
				}
			}
			if (written == 1) != (c.want == model.ArchiveFound) {
				t.Errorf("%d covers written", written)
			}

			_, err = w.changes.Undo(p.Change.ID)
			must(t, err)
			if !maps.Equal(testkit.Tree(t, w.folders[model.RootInbox]), before) || !maps.Equal(testkit.Tree(t, w.folders[model.RootLibrary]), library) {
				t.Error("not as before after undo")
			}
		})
	}
}

// A sure album in auto comes in without a cover when the archive is down.
func TestAutoWithoutArchive(t *testing.T) {
	w, _ := newEars(t)
	must(t, (change.Libraries{model.MusicLibrary: w.changes}).Adopt(model.MusicLibrary))
	w.prep.UseArchive(archiveStub{err: errors.New("gone")}, nil)
	w.answers["/release"] = `{"releases":[{"id":"` + ferry + `","title":"Night Ferry","track-count":2}]}`
	w.files(t, "auto/Fer", 2, ferryTags("Night Ferry", "Test Duo"))
	w.passes(t, 2)
	if !w.imported("auto/Fer") {
		t.Errorf("not imported: %+v", w.row(t, "auto/Fer"))
	}
}

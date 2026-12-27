package inbox

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// A misnamed file in auto waits for the owner; taken in, it gets the ending of
// its content and its tags (#288). The inbox keeps its names.
func TestImportMisnamed(t *testing.T) {
	w := mixedWorld(t)
	last := w.inInbox("auto/Mix/12.flac")
	must(t, os.Remove(last))
	testkit.Audio(t, last, model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Song 12"}, "TRACKNUMBER": {"12"}})
	must(t, os.Rename(last, w.inInbox("auto/Mix/12.mp3")))
	before := testkit.Tree(t, w.folders[model.RootInbox])

	w.passes(t, 2)
	row := w.rowOf(t, "auto/Mix")
	if w.audioIn(t) != 0 || !slices.Equal(row.Warnings(), []Warning{WarnEnding}) || row.AtOnce() {
		t.Fatalf("%d imported, warnings %v, problem %q", w.audioIn(t), row.Warnings(), row.Problem)
	}
	if want := []model.Misnamed{{File: "12.mp3", Format: model.FormatFLAC}}; !slices.Equal(row.Misnamed, want) {
		t.Errorf("misnamed %v", row.Misnamed)
	}
	if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, before) {
		t.Error("the inbox changed")
	}

	p, err := w.Preview(context.Background(), "auto/Mix", foggy, model.OriginOwner)
	must(t, err)
	at := slices.IndexFunc(p.Change.Steps, func(s model.Step) bool { return s.Kind == model.StepCopy && s.From.Rel == "auto/Mix/12.mp3" })
	if at < 0 {
		t.Fatalf("no copy of the file: %+v", p.Change.Steps)
	}
	to := p.Change.Steps[at].To
	must(t, w.changes.Apply(p.Change.ID))

	file := w.folders[model.RootLibrary] + "/" + to.Rel
	tags, err := taglib.ReadTags(file)
	must(t, err)
	if got := fmt.Sprint(to.Rel[len(to.Rel)-5:], tags["MUSICBRAINZ_ALBUMID"]); got != ".flac["+foggy+"]" {
		t.Errorf("%s: %s", to.Rel, got)
	}

	_, err = w.changes.Undo(p.Change.ID)
	must(t, err)
	if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, before) {
		t.Error("the inbox differs after undo")
	}
}

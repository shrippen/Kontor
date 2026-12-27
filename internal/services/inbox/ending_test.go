package inbox

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"

	"go.senan.xyz/taglib"

	"kontor/internal/model"
	"kontor/internal/services/change"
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

// A search from before the endings were looked at has them looked at by the
// next pass; until then it counts as not checked.
func TestEndingsOfOldSearch(t *testing.T) {
	w := mixedWorld(t)
	last := w.inInbox("auto/Mix/12.flac")
	must(t, os.Rename(last, w.inInbox("auto/Mix/12.mp3")))
	w.passes(t, 2)
	_, err := w.db.Exec("UPDATE matches SET misnamed = ''")
	must(t, err)
	if got := w.rowOf(t, "auto/Mix").Warnings(); !slices.Contains(got, WarnUnchecked) {
		t.Errorf("warnings %v", got)
	}

	w.passes(t, 1)
	if got := w.rowOf(t, "auto/Mix").Misnamed; len(got) != 1 {
		t.Errorf("misnamed %v", got)
	}
}

// An M4A behind an ID3 tag keeps its name, so it cannot be taken in: its tags
// would spoil it (#288). auto waits, the preview says why, nothing is changed.
func TestImportBehindID3(t *testing.T) {
	w := mixedWorld(t)
	last := w.inInbox("auto/Mix/12.flac")
	must(t, os.Remove(last))
	tags := model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Song 12"}, "TRACKNUMBER": {"12"}}
	mp3, m4a := w.inInbox("auto/Mix/12.mp3"), w.inInbox("auto/Mix/12.m4a")
	testkit.Audio(t, mp3, tags)
	testkit.Audio(t, m4a, nil)
	front, err := os.ReadFile(mp3)
	must(t, err)
	sound, err := os.ReadFile(m4a)
	must(t, err)
	must(t, os.Remove(m4a))
	must(t, os.WriteFile(mp3, append(front[:model.ID3Size(front)], sound...), 0o644))
	w.passes(t, 2)

	before := testkit.Tree(t, w.folders[model.RootInbox])
	row := w.rowOf(t, "auto/Mix")
	if w.audioIn(t) != 0 || !slices.Contains(row.Warnings(), WarnEnding) {
		t.Fatalf("%d imported, warnings %v", w.audioIn(t), row.Warnings())
	}

	_, err = w.Preview(context.Background(), "auto/Mix", foggy, model.OriginOwner)
	kept := new(change.KeptError)
	if !errors.As(err, &kept) || kept.File != "12.mp3" {
		t.Fatalf("preview: %v", err)
	}
	must(t, w.outcome(context.Background(), row.Found, workPreview, err, retryNever))
	if got := w.rowOf(t, "auto/Mix").Kept(); got == nil || got.File != "12.mp3" || got.Format != kept.Format {
		t.Errorf("kept %v of %q", got, w.rowOf(t, "auto/Mix").Problem)
	}
	if got := testkit.Tree(t, w.folders[model.RootInbox]); !maps.Equal(got, before) || w.audioIn(t) != 0 {
		t.Error("files changed")
	}
}

// A row stored without a look at the endings gets one by the next passes.
func TestEndingsStoredAsNil(t *testing.T) {
	w := mixedWorld(t)
	must(t, os.Rename(w.inInbox("auto/Mix/12.flac"), w.inInbox("auto/Mix/12.mp3")))
	w.passes(t, 2)
	row := w.rowOf(t, "auto/Mix").Found
	row.Misnamed = nil
	must(t, w.matches.Set(row))

	w.passes(t, 2)
	if got := w.rowOf(t, "auto/Mix").Misnamed; len(got) != 1 {
		t.Errorf("misnamed %v", got)
	}
}

// An import planned before is refused and leaves the folder free; the inbox
// says it in its own words.
func TestOldPreviewMisnamed(t *testing.T) {
	w := mixedWorld(t)
	must(t, os.Rename(w.inInbox("auto/Mix/12.flac"), w.inInbox("auto/Mix/12.mp3")))
	w.passes(t, 2)
	row := w.rowOf(t, "auto/Mix")
	err := &change.EndingError{File: "12.mp3"}
	must(t, w.outcome(context.Background(), row.Found, workImport, err, retryNever))
	if got := w.rowOf(t, "auto/Mix").OldPreview(); got != "12.mp3" {
		t.Errorf("old preview %q of %q", got, w.rowOf(t, "auto/Mix").Problem)
	}
}

package main

import (
	"context"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/drivers/keyfinder"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/testkit"
)

// listener hears 127.6 BPM and G#m in every track but the second.
type listener struct{ err error }

func (l listener) Tempo(_ context.Context, file string, _ time.Duration) (float64, error) {
	if filepath.Base(file) == "track 2.flac" {
		return 0, l.err
	}
	return 127.6, l.err
}

func (l listener) Key(_ context.Context, file string) (string, error) {
	if filepath.Base(file) == "track 2.flac" {
		return "", l.err
	}
	return "G#m", l.err
}

// An import adds tempo and key where they are missing; undo takes them back.
func TestImportTempoKey(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 2)
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.inbox.UseTempo(listener{})
	a.inbox.UseKeys(listener{})
	before := testkit.Tree(t, folders[model.RootInbox])

	id := importAlbum(t, a)
	told := 0
	for _, tags := range tagsBelow(t, folders[model.RootLibrary], ".flac") {
		if len(tags[model.TagTempo]) == 0 && len(tags[model.TagKey]) == 0 {
			continue
		}
		told++
		wantTags(t, tags, map[string]string{model.TagTempo: "128", model.TagKey: "G#m"})
	}
	if told != 1 {
		t.Errorf("%d tracks have tempo and key", told)
	}

	if _, err := a.changes.Undo(id); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, testkit.Tree(t, folders[model.RootInbox])) {
		t.Error("undo leaves another tree")
	}
}

// A tempo of 0 is none.
func TestImportTempoZero(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "new album", "a.flac"), model.Tags{
		"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"One"}, "TRACKNUMBER": {"1"}, "BPM": {"0"}})
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.inbox.UseTempo(listener{})

	importAlbum(t, a)
	for _, tags := range tagsBelow(t, folders[model.RootLibrary], ".flac") {
		wantTags(t, tags, map[string]string{model.TagTempo: "128"})
	}
}

// What a file says already stays, under whatever name.
func TestImportKeepsTempoKey(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootInbox], "own", "a.flac"), model.Tags{
		"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"One"}, "TRACKNUMBER": {"1"},
		"BPM": {"90"}, "INITIAL_KEY": {"C"}})
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.inbox.UseTempo(listener{})
	a.inbox.UseKeys(listener{})

	got, err := a.inbox.Preview(context.Background(), "own", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range got.Change.Steps {
		if len(step.After[model.TagTempo]) > 0 || len(step.After[model.TagKey]) > 0 {
			t.Errorf("%+v", step.After)
		}
	}
}

// A missing program stops the preview: the folder is not to blame.
func TestKeyProgramGone(t *testing.T) {
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "new album", ".flac", 1)
	a := loudApp(t, folders, nil, plan.TagRules{})
	a.inbox.UseKeys(listener{err: keyfinder.ErrMissing})
	if _, err := a.inbox.Preview(context.Background(), "new album", "", model.OriginOwner); err == nil {
		t.Error("no error")
	}
}

package library_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const (
	editFolder = "Ann/Fog"
	editWait   = 30 * time.Second
)

// editable is a world whose owner may edit, with nothing in it yet.
func editable(t *testing.T) world {
	t.Helper()
	w := newWorld(t)
	changes := change.New(repos.NewChanges(w.db), repos.NewMark(w.db), apply.New(w.folders, apply.Writable), w.folders)
	if err := (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	queue := jobs.New()
	w.library.UseChanges(changes, queue)
	w.changes = changes
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	for !queue.Serving() {
		time.Sleep(time.Millisecond)
	}
	return w
}

// editing is a world with an album of two tracks in the catalogue, whose
// owner may edit it.
func editing(t *testing.T) world {
	t.Helper()
	w := editable(t)
	w.audio(t, editFolder+"/1.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}, "GENRE": {"Pop"}, "COMMENT": {"a\nb"}, "ISRC": {"X1"}, "YEAR": {"1999"}})
	w.audio(t, editFolder+"/2.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Two"}, "GENRE": {"Rock", "Folk"}, "COMMENT": {"a\nb"}, "ISRC": {"X2"}, "YEAR": {"1999"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	return w
}

// untouched is a form sent back as it was shown.
func (w world) untouched(t *testing.T) library.Wanted {
	t.Helper()
	form, err := w.library.Form(editFolder)
	if err != nil {
		t.Fatal(err)
	}
	want := library.Wanted{Stamp: form.Stamp, Album: map[string]string{}, Tracks: map[int]map[string]string{}}
	for _, field := range slices.Concat(form.Fields, form.More) {
		if !field.Mixed {
			want.Album[field.Name] = field.Value
		}
	}
	for i, track := range form.Tracks {
		want.Tracks[i] = map[string]string{}
		for _, field := range slices.Concat(track.Fields, track.More) {
			want.Tracks[i][field.Name] = field.Value
		}
	}
	return want
}

// settled waits until nothing of the edit runs.
func (w world) settled(t *testing.T) library.Edit {
	t.Helper()
	for deadline := time.Now().Add(editWait); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if edit, err := w.library.Editing(editFolder); err != nil {
			t.Fatal(err)
		} else if !edit.Waiting {
			return edit
		}
	}
	t.Fatal("timed out")
	return library.Edit{}
}

func (w world) tags(t *testing.T, name string) model.Tags {
	t.Helper()
	tags, err := taglib.ReadTags(w.path(editFolder + "/" + name))
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

func TestForm(t *testing.T) {
	w := editing(t)
	form, err := w.library.Form(editFolder)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(form.Fields); got != "[{ALBUM Fog false } {ALBUMARTIST Ann false } {DATE  false YEAR} {ORIGINALDATE  false } {GENRE  true } {LABEL  false } {RELEASETYPE  false }]" {
		t.Errorf("album: %s", got)
	}
	if got := fmt.Sprint(form.More); got != "[{COMMENT ab false } {YEAR 1999 false }]" {
		t.Errorf("more: %s", got)
	}
	if got := fmt.Sprint(form.Tracks[1]); got != "{2.flac [{DISCNUMBER  false } {TRACKNUMBER  false } {TITLE Two false } {ARTIST  false }] [{ISRC X2 false }]}" {
		t.Errorf("track: %s", got)
	}
	if err := w.library.AskEdit(editFolder, w.untouched(t)); !errors.Is(err, library.ErrSame) {
		t.Errorf("an untouched form: %v, want ErrSame", err)
	}
}

// sizes is how many files, changes of all files and files with others there are.
func sizes(s change.Summary) [3]int { return [3]int{len(s.Files), len(s.Common), len(s.Apart)} }

// Nothing is written before the owner's yes; then the files and the
// catalogue have the new tags.
func TestEdit(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Album["GENRE"], want.Album["DATE"], want.Album["YEAR"] = "Jazz; Folk ;", "2001", ""
	want.New = library.Field{Name: "mood ", Value: "calm"}
	want.Tracks[1]["TITLE"] = "Second"
	before := testkit.Tree(t, w.folders[model.RootLibrary])

	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	if edit.Failed != nil || edit.Planned == 0 || sizes(edit.Summary) != [3]int{2, 3, 2} || edit.Originals != 2 {
		t.Fatalf("preview: %+v", edit)
	}
	if !maps.Equal(testkit.Tree(t, w.folders[model.RootLibrary]), before) {
		t.Fatal("the preview wrote")
	}

	if err := w.library.AskWrite(editFolder, edit.Planned+1); !errors.Is(err, library.ErrNoEdit) {
		t.Errorf("another preview: %v", err)
	}
	if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
		t.Fatal(err)
	}
	if edit = w.settled(t); edit.Failed != nil || edit.Planned != 0 {
		t.Fatalf("written: %+v", edit)
	}
	for name, title := range map[string]string{"1.flac": "One", "2.flac": "Second"} {
		tags := w.tags(t, name)
		got := fmt.Sprintf("%q", []any{tags["TITLE"], tags["GENRE"], tags["DATE"], tags["YEAR"], tags["MOOD"], tags["COMMENT"]})
		if want := fmt.Sprintf(`[[%q] ["Jazz" "Folk"] ["2001"] [] ["calm"] ["a\nb"]]`, title); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if entry, err := w.library.Album(editFolder); err != nil || entry.Album.Year != 2001 {
		t.Errorf("catalogue: %+v %v", entry.Album, err)
	}
}

// The cover of an edited album stays on the pages; no scan need come first.
func TestEditCover(t *testing.T) {
	w := editing(t)
	if err := os.WriteFile(w.path(editFolder+"/cover.png"), png(t, color.RGBA{R: 200, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	thumb := func() []byte {
		data, err := repos.NewAlbums(w.db).Thumb(editFolder)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := thumb()

	want := w.untouched(t)
	want.Album["GENRE"] = "Jazz"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskWrite(editFolder, w.settled(t).Planned); err != nil {
		t.Fatal(err)
	}
	if edit := w.settled(t); edit.Failed != nil {
		t.Fatal(edit.Failed)
	}
	if len(before) == 0 || !bytes.Equal(thumb(), before) {
		t.Errorf("%d bytes of cover, before %d", len(thumb()), len(before))
	}
}

// A tag that differs is emptied only by its box.
func TestEditClear(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.Clear = []string{"GENRE", "ALBUM"}
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	if edit.Failed != nil || len(edit.Summary.Apart) != 2 || len(edit.Summary.Apart[0].Tags) != 1 || edit.Summary.Apart[0].Tags[0].Name != "GENRE" || edit.Summary.Apart[0].Tags[0].Kind != change.TagRemoved {
		t.Errorf("%+v", edit)
	}
}

// An empty field says where else the files have it.
func TestFormSpelling(t *testing.T) {
	form, err := editing(t).library.Form(editFolder)
	if err != nil || form.Fields[2].Name != "DATE" || form.Fields[2].Also != "YEAR" || form.Fields[5].Also != "" {
		t.Errorf("%+v %v", form.Fields, err)
	}
}

// Above the most fields a form can have, the tracks show only the usual ones.
func TestFormCut(t *testing.T) {
	w := newWorld(t)
	entry := model.Entry{Album: model.Album{Folder: editFolder}}
	for i := range 2000 {
		name := fmt.Sprintf("%04d.flac", i)
		entry.Tracks = append(entry.Tracks, model.TrackRow{Name: name, Track: model.Track{Place: model.Place{Root: model.RootLibrary, Rel: editFolder + "/" + name}, Tags: model.Tags{"ISRC": {name}}}})
	}
	if err := w.albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	form, err := w.library.Form(editFolder)
	if err != nil || !form.Cut || len(form.Tracks[0].More) != 0 || len(form.Tracks[0].Fields) == 0 {
		t.Errorf("cut %v, %+v, %v", form.Cut, form.Tracks[:1], err)
	}
}

func TestEditRefused(t *testing.T) {
	w := editing(t)
	for name, c := range map[string]struct {
		alter func(*library.Wanted)
		want  error
	}{
		"old form": {func(want *library.Wanted) { want.Stamp = "x" }, library.ErrStale},
		"bad name": {func(want *library.Wanted) { want.New.Name = "A=B" }, library.ErrTagName},
		"lyrics":   {func(want *library.Wanted) { want.New.Name = "Lyrics" }, library.ErrTagName},
	} {
		want := w.untouched(t)
		c.alter(&want)
		if err := w.library.AskEdit(editFolder, want); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if err := w.library.AskEdit("No/Album", library.Wanted{}); !errors.Is(err, library.ErrNoAlbum) {
		t.Errorf("no album: %v", err)
	}

	// The file changed, the catalogue does not know yet.
	want := w.untouched(t)
	want.Album["LABEL"] = "New"
	w.audio(t, editFolder+"/1.flac", model.Tags{"TITLE": {"mine"}})
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	if edit := w.settled(t); !errors.Is(edit.Failed, library.ErrStale) || edit.Planned != 0 {
		t.Errorf("changed since the scan: %+v", edit)
	}

	off := newWorld(t)
	if err := off.library.AskEdit(editFolder, library.Wanted{}); !errors.Is(err, library.ErrReadOnly) {
		t.Errorf("without changes: %v", err)
	}
}

// A preview is gone once the album changed by another change.
func TestEditPreviewOutdated(t *testing.T) {
	w := editing(t)
	for _, label := range []string{"A", "B"} {
		want := w.untouched(t)
		want.Album["LABEL"] = label
		if err := w.library.AskEdit(editFolder, want); err != nil {
			t.Fatal(err)
		}
		w.settled(t)
	}
	edit := w.settled(t)
	if len(edit.Summary.Common) == 0 || edit.Summary.Common[0].Will != "B" {
		t.Fatalf("not the newest preview: %+v", edit)
	}
	if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
		t.Fatal(err)
	}
	if edit = w.settled(t); edit.Planned != 0 || edit.Failed != nil {
		t.Errorf("an old preview is offered: %+v", edit)
	}

	// Removing a file by hand makes writing fail, not the page.
	want := w.untouched(t)
	want.Album["LABEL"] = "C"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	edit = w.settled(t)
	if err := os.Remove(w.path(editFolder + "/2.flac")); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
		t.Fatalf("%v: %+v", err, edit)
	}
	if edit = w.settled(t); !errors.Is(edit.Failed, change.ErrChanged) {
		t.Errorf("a file is gone: %+v", edit)
	}
}

// A file whose tags cannot be written is told instead of a preview that
// would fail, and stays as it is.
func TestEditUnfit(t *testing.T) {
	const small = "iTunNORM"
	w := editing(t)
	name := editFolder + "/3.m4b"
	w.audio(t, name, model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"Three"}, strings.ToUpper(small): {"1"}})
	data, err := os.ReadFile(w.path(name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.path(name), bytes.Replace(data, []byte(strings.ToUpper(small)), []byte(small), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	before := testkit.Tree(t, w.folders[model.RootLibrary])

	want := w.untouched(t)
	want.Album["LABEL"] = "New"
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	var unfit *change.UnfitError
	if !errors.As(edit.Failed, &unfit) || unfit.File != "3.m4b" || unfit.Tag != small || edit.Planned != 0 {
		t.Errorf("%+v", edit)
	}
	if !maps.Equal(testkit.Tree(t, w.folders[model.RootLibrary]), before) {
		t.Error("the preview wrote")
	}
}

// Without the guard of services/albumcare nothing knows whether an album is one
// of several discs: an edit that gives it a value of the album is refused (Z-04).
func TestAlbumGainUnguarded(t *testing.T) {
	w := editing(t)
	want := w.untouched(t)
	want.New = library.Field{Name: model.TagAlbumGain, Value: "-1.00 dB"}
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	planned := w.settled(t).Planned
	before := testkit.Tree(t, w.folders[model.RootLibrary])

	if err := w.library.AskWrite(editFolder, planned); !errors.Is(err, library.ErrSharedValue) {
		t.Errorf("page: %v", err)
	}
	if err := w.changes.Apply(planned); !errors.Is(err, library.ErrSharedValue) {
		t.Errorf("apply: %v", err)
	}
	if !maps.Equal(before, testkit.Tree(t, w.folders[model.RootLibrary])) {
		t.Error("the value was written")
	}
}

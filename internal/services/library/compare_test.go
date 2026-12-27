package library_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
)

const fogID = "11111111-2222-3333-4444-555555555555"

// fogEntry is what MusicBrainz says of the album of editing: another name,
// another title of the second track, a date.
func fogEntry() model.Release {
	track := func(number, title string) model.ReleaseTrack {
		return model.ReleaseTrack{Tags: model.Tags{"ALBUM": {"The Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {title},
			"TRACKNUMBER": {number}, "DATE": {"2001"}, "MUSICBRAINZ_ALBUMID": {fogID}}}
	}
	return model.Release{ID: fogID, Tracks: []model.ReleaseTrack{track("1", "One"), track("2", "Two!")}}
}

// comparing is editing with numbered tracks and a MusicBrainz to ask.
func comparing(t *testing.T, release model.Release, rules settings.Tags) (world, *catalogue) {
	t.Helper()
	w := editable(t)
	for i, title := range []string{"One", "Two"} {
		w.audio(t, fmt.Sprintf("%s/%d.flac", editFolder, i+1), model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"},
			"TITLE": {title}, "TRACKNUMBER": {fmt.Sprint(i + 1)}, "YEAR": {"1999"}, "GENRE": {"Pop"}})
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})

	queue := jobs.New()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	byTag, err := plan.NewTagRules(rules)
	if err != nil {
		t.Fatal(err)
	}
	from := &catalogue{releases: map[string]model.Release{fogID: release}}
	w.library.UseJobs(queue, func() (int64, error) { return 0, nil })
	w.library.UseReleases(from, settings.ArtistLanguage{}, byTag)
	return w, from
}

// compared asks and waits for the answer.
func (w world) compared(t *testing.T, id string) library.Comparison {
	t.Helper()
	if err := w.library.AskCompare(editFolder, id); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(editWait); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		found, err := w.library.Comparison(editFolder)
		if err != nil {
			t.Fatal(err)
		}
		if !found.Waiting {
			return found
		}
	}
	t.Fatal("timed out")
	return library.Comparison{}
}

// pickAll picks every row that differs, but those of the tags left.
func pickAll(found library.Comparison, left ...string) []library.Picked {
	var out []library.Picked
	for i, field := range found.Fields {
		for j := range field.Rows {
			if field.Differ && !slices.Contains(left, field.Tag) {
				out = append(out, library.Picked{Field: i, Row: j})
			}
		}
	}
	return out
}

// differing lists the fields that differ: tag, file, old, new.
func differing(found library.Comparison) string {
	var out []string
	for _, field := range found.Fields {
		for _, row := range field.Rows {
			if field.Differ {
				out = append(out, fmt.Sprintf("%s %s %s>%s", field.Tag, row.File, strings.Join(row.Is, ";"), strings.Join(row.Now, ";")))
			}
		}
	}
	return strings.Join(out, "|")
}

// taken writes the preview of the picked rows.
func (w world) take(t *testing.T, found library.Comparison, picked []library.Picked) {
	t.Helper()
	if err := w.library.AskTake(editFolder, found.Stamp, picked); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	if edit.Failed != nil || edit.Planned == 0 {
		t.Fatalf("preview: %+v", edit)
	}
	if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
		t.Fatal(err)
	}
	if edit = w.settled(t); edit.Failed != nil {
		t.Fatal(edit.Failed)
	}
}

// Field by field: what differs is listed, what is picked is written, under the
// name of the release, and nothing else.
func TestCompare(t *testing.T) {
	w, _ := comparing(t, fogEntry(), settings.Tags{})
	found := w.compared(t, fogID)
	want := "ALBUM  Fog>The Fog|DATE  1999>2001|MUSICBRAINZ_ALBUMID  >" + fogID + "|TITLE 2.flac Two>Two!"
	if got := differing(found); got != want || !found.Can || found.Unfit {
		t.Fatalf("%q, want %q: %+v", got, want, found)
	}

	w.take(t, found, pickAll(found, "ALBUM"))
	tags := w.tags(t, "2.flac")
	for name, value := range map[string]string{"ALBUM": "[Fog]", "DATE": "[2001]", "TITLE": "[Two!]", "GENRE": "[Pop]", "YEAR": "[]"} {
		if got := fmt.Sprint(tags[name]); got != value {
			t.Errorf("%s: %s, want %s", name, got, value)
		}
	}
	if found, err := w.library.Comparison(editFolder); err != nil || differing(found) != "ALBUM  Fog>The Fog" {
		t.Errorf("after writing: %+v, %v", found, err)
	}
}

// Another release is named by address; the rules of the tags hold.
func TestCompareOtherAndRules(t *testing.T) {
	w, _ := comparing(t, fogEntry(), settings.Tags{Keep: []string{"DATE"}, Ignore: []string{"ALBUM"}})
	found := w.compared(t, "https://musicbrainz.org/release/"+fogID)
	if got := differing(found); strings.Contains(got, "ALBUM ") || strings.Contains(got, "DATE") || !strings.Contains(got, "TITLE") {
		t.Errorf("%q", got)
	}
	if err := w.library.AskCompare(editFolder, "nonsense"); !errors.Is(err, library.ErrNotRelease) {
		t.Errorf("nonsense: %v", err)
	}
	// Without an ID in the files or the form there is nothing to ask for.
	if err := w.library.AskCompare(editFolder, ""); !errors.Is(err, library.ErrNotRelease) {
		t.Errorf("no ID: %v", err)
	}
}

// A release that does not fit proposes nothing; a gone one says so.
func TestCompareUnfit(t *testing.T) {
	short := fogEntry()
	short.Tracks = short.Tracks[:1]
	w, from := comparing(t, short, settings.Tags{})
	found := w.compared(t, fogID)
	if !found.Unfit || len(found.Fields) > 0 {
		t.Errorf("%+v", found)
	}
	if err := w.library.AskTake(editFolder, found.Stamp, []library.Picked{{}}); !errors.Is(err, library.ErrStale) {
		t.Errorf("taken though unfit: %v", err)
	}

	from.releases, from.err = nil, errors.New("busy")
	if found = w.compared(t, fogID); found.Failed == nil || found.ReleaseID != "" {
		t.Errorf("busy: %+v", found)
	}
}

// A form shown before the files or the answer changed takes nothing, nor
// does an empty one.
func TestCompareStale(t *testing.T) {
	w, _ := comparing(t, fogEntry(), settings.Tags{})
	found := w.compared(t, fogID)
	if err := w.library.AskTake(editFolder, "old", pickAll(found)); !errors.Is(err, library.ErrStale) {
		t.Errorf("stale: %v", err)
	}
	if err := w.library.AskTake(editFolder, found.Stamp, []library.Picked{{Field: 99}, {Field: 0, Row: 9}}); !errors.Is(err, library.ErrSame) {
		t.Errorf("nothing: %v", err)
	}
}

// A protected field is shown but not taken, not even by a preview made
// before; freed it is taken again (T-03).
func TestProtected(t *testing.T) {
	w, _ := comparing(t, fogEntry(), settings.Tags{})
	if err := w.library.SetKept(editFolder, "DATE", library.GuardField); err != nil {
		t.Fatal(err)
	}
	found := w.compared(t, fogID)
	for _, field := range found.Fields {
		if field.Kept != (field.Tag == "DATE") {
			t.Errorf("%s protected: %v", field.Tag, field.Kept)
		}
	}
	if err := w.library.AskTake(editFolder, found.Stamp, pickAll(found)); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	if edit.Planned == 0 {
		t.Fatalf("preview: %+v", edit)
	}
	if err := w.library.SetKept(editFolder, "ALBUM", library.GuardField); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskWrite(editFolder, edit.Planned); !errors.Is(err, library.ErrKept) {
		t.Errorf("written though protected since: %v", err)
	}

	w.take(t, w.compared(t, fogID), pickAll(found))
	tags := w.tags(t, "1.flac")
	if got := fmt.Sprint(tags["ALBUM"], tags["YEAR"], tags["DATE"]); got != "[Fog] [1999] []" {
		t.Errorf("protected: %s", got)
	}

	// By hand it may change.
	form := w.untouched(t)
	form.Album["ALBUM"] = "Haze"
	if err := w.library.AskEdit(editFolder, form); err != nil {
		t.Fatal(err)
	}
	edit = w.settled(t)
	if err := w.library.AskWrite(editFolder, edit.Planned); err != nil {
		t.Fatal(err)
	}
	w.settled(t)
	if got := fmt.Sprint(w.tags(t, "1.flac")["ALBUM"]); got != "[Haze]" {
		t.Errorf("by hand: %s", got)
	}
	if err := w.library.SetKept(editFolder, "DATE", library.FreeField); err != nil {
		t.Fatal(err)
	}
	if got := differing(w.compared(t, fogID)); !strings.Contains(got, "DATE  1999>2001") {
		t.Errorf("freed: %q", got)
	}
}

// Protection outlives a new reading and a move of the folder; what is
// protected is no changed entry.
func TestProtectedFollows(t *testing.T) {
	w, from := comparing(t, fogEntry(), settings.Tags{})
	w.take(t, w.compared(t, fogID), []library.Picked{{Field: 3}})
	w.scan(t, library.Result{Albums: 1, Read: 0})
	if err := w.library.SetKept(editFolder, "ALBUM", library.GuardField); err != nil {
		t.Fatal(err)
	}

	next := fogEntry()
	next.Tracks[0].Tags["ALBUM"] = []string{"Fog, again"}
	next.Tracks[1].Tags["TITLE"] = []string{"Two?"}
	from.releases[fogID] = next
	if err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	all, err := w.library.Revised()
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(all); strings.Contains(got, "ALBUM Fog") || !strings.Contains(got, "TITLE") {
		t.Errorf("revised: %s", got)
	}

	if err := os.Rename(w.path(editFolder), w.path("Ann/Moved")); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1, Gone: 1})
	if kept, err := w.library.Kept("Ann/Moved"); err != nil || fmt.Sprint(kept) != "[ALBUM]" {
		t.Errorf("after the move: %v, %v", kept, err)
	}
}

// Taking from the comparison settles the changed entry, though a field was
// left; an undo brings it back with the next check (Z-03).
func TestTakenSettles(t *testing.T) {
	w, from := comparing(t, fogEntry(), settings.Tags{})
	w.take(t, w.compared(t, fogID), []library.Picked{{Field: 3}})
	at := time.Now()
	from.releases[fogID] = fogEntry()
	check := func(days int) int {
		t.Helper()
		if err := w.library.CheckRevised(context.Background(), from, settings.ArtistLanguage{}, at.Add(time.Duration(days)*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		all, err := w.library.Revised()
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	if n := check(31); n != 0 {
		t.Fatalf("what was left when the ID was taken: %d rows", n)
	}
	next := fogEntry()
	next.Tracks[0].Tags["ALBUM"] = []string{"Fog, again"}
	from.releases[fogID] = next
	if n := check(62); n != 1 {
		t.Fatalf("a new difference: %d rows", n)
	}

	// DATE is taken, the two names are left: the row goes all the same.
	w.take(t, w.compared(t, fogID), []library.Picked{{Field: 2}})
	if all, err := w.library.Revised(); err != nil || len(all) != 0 {
		t.Errorf("after taking: %v, %v", all, err)
	}
	if n := check(93); n != 0 {
		t.Errorf("asked again, nothing new: %d rows", n)
	}
}

// A field protected after the preview is not written, whoever applies it: the
// command line does not ask the page (T-03).
func TestCompareKeptSince(t *testing.T) {
	w, _ := comparing(t, fogEntry(), settings.Tags{})
	found := w.compared(t, fogID)
	if err := w.library.AskTake(editFolder, found.Stamp, pickAll(found)); err != nil {
		t.Fatal(err)
	}
	edit := w.settled(t)
	if err := w.library.SetKept(editFolder, "ALBUM", library.GuardField); err != nil {
		t.Fatal(err)
	}

	if err := w.changes.Apply(edit.Planned); !errors.Is(err, library.ErrKept) {
		t.Errorf("apply: %v, want ErrKept", err)
	}
	if got := fmt.Sprint(w.tags(t, "1.flac")["ALBUM"]); got != "[Fog]" {
		t.Errorf("the protected field was written: %s", got)
	}
}

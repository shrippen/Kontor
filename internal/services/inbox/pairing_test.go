package inbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// pairWorld has a folder whose files match nothing of ferry: its queue is
// served and the library may be written.
func pairWorld(t *testing.T, folder string, names ...string) *waitWorld {
	t.Helper()
	w, _ := newEars(t)
	w.deafen()
	must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	for _, name := range names {
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, name), model.Tags{"COMMENT": {name}})
	}
	// Searched now, not in the future: a preview made later is the newer one.
	w.rules.Quiet = 0
	w.pass(t, time.Now())

	serve(t, w)
	return w
}

// serve takes what is asked of the world until the test ends.
func serve(t *testing.T, w *waitWorld) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for !w.Writes() {
		time.Sleep(time.Millisecond)
	}
}

// idle waits until what was asked is done.
func (w *waitWorld) idle(t *testing.T, folder string) {
	t.Helper()
	// Long enough for a loaded machine.
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if w.work(folder) == (atWork{}) && !w.queue.Busy(askPair, folder) {
			return
		}
	}
	t.Fatal("still at work")
}

// read has the pairing of the folder with ferry read.
func (w *waitWorld) read(t *testing.T, folder string) PairView {
	t.Helper()
	must(t, w.AskPairing(folder, ferry))
	w.idle(t, folder)
	view, err := w.Pairing(folder)
	must(t, err)
	return view
}

// copies are the files the newest preview of the folder takes, each with the
// title it gets.
func (w *waitWorld) copies(t *testing.T, folder string) map[string]string {
	t.Helper()
	planned, err := w.changes.Planned(folder)
	must(t, err)
	out := map[string]string{}
	for _, step := range planned.Steps {
		if step.Kind == model.StepCopy {
			out[filepath.Base(step.From.Rel)] = strings.TrimSuffix(filepath.Base(step.To.Rel), ".flac")
		}
	}
	return out
}

// A choice with a track twice, a file open or no track is refused, and one
// for another release or other files.
func TestPairRefused(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac", "c.flac")
	w.read(t, folder)

	for name, c := range map[string]struct {
		chosen []int
		want   error
	}{
		"a track twice":  {[]int{0, 0, model.NotPart}, prepare.ErrTwice},
		"a file open":    {[]int{0, 1, model.Unchosen}, ErrUnchosen},
		"no such track":  {[]int{0, 2, model.NotPart}, ErrUnchosen},
		"nothing":        {[]int{model.NotPart, model.NotPart, model.NotPart}, prepare.ErrNoTrack},
		"a file missing": {[]int{0, 1}, ErrNoPairing},
	} {
		if err := w.Pair(folder, ferry, c.chosen); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if err := w.Pair(folder, later, []int{0, 1, model.NotPart}); !errors.Is(err, ErrNoPairing) {
		t.Errorf("another release: %v", err)
	}
}

// The owner assigns by hand what match refuses; the file left out stays in
// the inbox and waits for him.
func TestPairByHand(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac", "c.flac")
	if _, err := w.Preview(context.Background(), folder, ferry, model.OriginOwner); err == nil {
		t.Fatal("match takes three files for two tracks")
	}

	view := w.read(t, folder)
	if view.State != PairReady || len(view.Inbox) != 3 || len(view.Tracks) != 2 || view.Chosen != nil {
		t.Fatalf("view %+v", view)
	}
	if view.Inbox[0].Proposed != model.Unchosen || view.Inbox[0].Length == 0 || view.Tracks[1].Number != 2 {
		t.Errorf("rows %+v, tracks %+v", view.Inbox, view.Tracks)
	}

	must(t, w.Pair(folder, ferry, []int{1, model.NotPart, 0}))
	w.idle(t, folder)
	got := w.copies(t, folder)
	if len(got) != 2 || got["a.flac"] != "Open Sea" || got["c.flac"] != "Harbour" {
		t.Fatalf("copies %v", got)
	}

	w.storedLeaving(t, folder, "b.flac")
}

// storedLeaving stores the preview of the folder: the file left out stays and
// waits for the owner.
func (w *waitWorld) storedLeaving(t *testing.T, folder, left string) {
	t.Helper()
	planned, err := w.changes.Planned(folder)
	must(t, err)
	must(t, w.AskStore(folder, planned.ID))
	w.idle(t, folder)

	if _, err := os.Stat(filepath.Join(w.folders[model.RootInbox], folder, left)); err != nil {
		t.Errorf("the file left out: %v", err)
	}
	if row := w.row(t, folder); row.Problem.Kind != model.ProblemLeftOut || row.Files != 1 {
		t.Errorf("row %+v", row)
	}
	if view, err := w.Pairing(folder); err != nil || view.State != PairNone {
		t.Errorf("after storing: %+v %v", view, err)
	}
}

// A choice holds for the files read only, says so once the folder changed,
// and never reaches a preview then.
func TestPairExpires(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac")
	w.read(t, folder)
	must(t, w.Pair(folder, ferry, []int{1, 0}))
	w.idle(t, folder)

	row := w.rowOf(t, folder)
	if !row.Paired || row.Unpaired {
		t.Fatalf("row %+v", row)
	}

	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, "c.flac"), nil)
	w.pass(t, time.Now().Add(time.Hour))
	if row = w.rowOf(t, folder); row.Paired || !row.Unpaired {
		t.Errorf("row %+v", row)
	}
	view, err := w.Pairing(folder)
	if err != nil || view.State != PairExpired {
		t.Errorf("%+v %v", view.State, err)
	}
	if err := w.Pair(folder, ferry, []int{1, 0}); !errors.Is(err, ErrNoPairing) {
		t.Errorf("an old choice: %v", err)
	}
	if pair, err := w.pairedFor(folder, ferry); pair != nil || err != nil {
		t.Errorf("an old choice reaches a preview: %v %v", pair, err)
	}
}

// Files that changed under their names since they were read are not the ones
// chosen, also before a search sees it.
func TestPairOtherFiles(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac")
	view := w.read(t, folder)
	view.Chosen = []int{1, 0}
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, "a.flac"), model.Tags{"COMMENT": {"other"}})

	_, err := w.prep.PreviewPaired(context.Background(), folder, ferry, model.OriginOwner, prepare.PreviewAdd, "", &view.Pairing, nil)
	if !errors.Is(err, prepare.ErrPairing) {
		t.Errorf("preview: %v", err)
	}
}

// A choice is for the release as the owner saw it: tracks named anew since
// are refused.
func TestPairOtherRelease(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac")
	view := w.read(t, folder)
	view.Chosen = []int{1, 0}
	w.answers["/release/"+ferry] = strings.ReplaceAll(w.answers["/release/"+ferry], `"Open Sea"`, `"Wide Sea"`)

	_, err := w.prep.PreviewPaired(context.Background(), folder, ferry, model.OriginOwner, prepare.PreviewAdd, "", &view.Pairing, nil)
	if !errors.Is(err, prepare.ErrPairing) {
		t.Errorf("preview: %v", err)
	}
}

// auto never imports with a choice of the owner, and not past it: the folder
// waits for him, also without a preview.
func TestPairHoldsAuto(t *testing.T) {
	const folder = "auto/Ferry"
	w := pairWorld(t, "preview/Other", "a.flac")
	for i, title := range []string{"Harbour", "Open Sea"} {
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, title+".flac"),
			model.Tags{"TITLE": {title}, "TRACKNUMBER": {string(rune('1' + i))}, "ALBUM": {"Night Ferry"}, "ALBUMARTIST": {"Test Duo"}, "ARTIST": {"Test Duo"}})
	}
	w.answers["/release"] = `{"releases":[{"id":"` + ferry + `","title":"Night Ferry","track-count":2}]}`
	must(t, w.Pass(context.Background(), time.Now().Add(time.Minute), OnlySearch))
	if row := w.row(t, folder); !isSure(row, w.rules.Sure) {
		t.Fatalf("not sure: %+v", row.Candidates)
	}
	view := w.read(t, folder)
	if view.Inbox[0].Proposed != 0 || view.Inbox[1].Proposed != 1 {
		t.Errorf("proposed %+v", view.Inbox)
	}
	view.Chosen = []int{1, 0}
	must(t, w.matches.SetPairing(view.Pairing))

	w.pass(t, time.Now().Add(time.Hour))
	if id, _, err := w.changes.Tried(folder); err != nil || id != 0 {
		t.Fatalf("imported: change %d %v", id, err)
	}
	if row := w.rowOf(t, folder); row.Auto {
		t.Error("the row says Kontor imports it")
	}

	// Asked by auto, the choice is not used; by the owner it is.
	for origin, want := range map[model.ChangeOrigin]string{model.OriginAuto: "Harbour", model.OriginOwner: "Open Sea"} {
		p, err := w.Preview(context.Background(), folder, ferry, origin)
		must(t, err)
		for _, step := range p.Change.Steps {
			got := strings.TrimSuffix(filepath.Base(step.To.Rel), ".flac")
			if step.Kind == model.StepCopy && filepath.Base(step.From.Rel) == "Harbour.flac" && got != want {
				t.Errorf("%s: Harbour.flac becomes %q, want %q", origin, got, want)
			}
		}
	}
}

// rowOf is the row of a folder as the page lists it.
func (w *waitWorld) rowOf(t *testing.T, folder string) Result {
	t.Helper()
	rows, err := w.Results()
	must(t, err)
	at := slices.IndexFunc(rows, func(r Result) bool { return r.Folder == folder })
	if at < 0 {
		t.Fatalf("no row %s", folder)
	}
	return rows[at]
}

// previewed reads the folder, assigns it and returns the preview that gave.
func (w *waitWorld) previewed(t *testing.T, folder string, chosen ...int) int64 {
	t.Helper()
	w.read(t, folder)
	must(t, w.Pair(folder, ferry, chosen))
	w.idle(t, folder)
	planned, err := w.changes.Planned(folder)
	must(t, err)
	if planned.ID == 0 {
		t.Fatalf("no preview: %+v", w.row(t, folder))
	}
	return planned.ID
}

// unstorable says that the preview can be stored no longer.
func (w *waitWorld) unstorable(t *testing.T, folder string, id int64) {
	t.Helper()
	if row := w.rowOf(t, folder); row.Seen() != 0 || row.Stage() == model.StageReady {
		t.Errorf("the old preview is still offered: %d, %s", row.Seen(), row.Stage())
	}
	if err := w.AskStore(folder, id); !errors.Is(err, ErrNoPlan) {
		t.Errorf("store of the old preview: %v, want %v", err, ErrNoPlan)
	}
	// Nor by its number, as "kontor apply" does.
	if err := w.changes.Apply(id); !errors.Is(err, change.ErrReassigned) {
		t.Errorf("apply of the old preview: %v, want %v", err, change.ErrReassigned)
	}
}

// A preview made with another assignment cannot be stored, also when the one
// of the new assignment fails.
func TestPairChangedVoids(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac")
	old := w.previewed(t, folder, 0, 1)

	// The release changes after the files were read: the new preview fails.
	w.answers["/release/"+ferry] = strings.ReplaceAll(w.answers["/release/"+ferry], `"Open Sea"`, `"Wide Sea"`)
	must(t, w.Pair(folder, ferry, []int{1, 0}))
	w.idle(t, folder)
	if row := w.row(t, folder); !row.Problem.Any() {
		t.Fatalf("the new preview did not fail: %+v", row)
	}
	w.unstorable(t, folder, old)
}

// So does discarding the assignment.
func TestPairDroppedVoids(t *testing.T) {
	const folder = "preview/Bare"
	w := pairWorld(t, folder, "a.flac", "b.flac")
	old := w.previewed(t, folder, 1, 0)
	must(t, w.Unpair(folder))
	w.idle(t, folder)
	w.unstorable(t, folder, old)
}

// ferryIn imports the titles of ferry into the library, from a folder of
// their own.
func (w *waitWorld) ferryIn(t *testing.T, titles ...string) {
	t.Helper()
	const folder = "preview/Old"
	for i, title := range titles {
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, title+".flac"),
			model.Tags{"TITLE": {title}, "TRACKNUMBER": {string(rune('1' + i))}})
	}
	p, err := w.Preview(context.Background(), folder, ferry, model.OriginOwner)
	must(t, err)
	must(t, w.changes.Apply(p.Change.ID))
}

// thereWorld has these titles of ferry in the library, and an untagged folder
// assigned to it: a is Harbour, b Open Sea, c is not part of it.
func thereWorld(t *testing.T, titles ...string) *waitWorld {
	t.Helper()
	w := pairWorld(t, "preview/Bare", "a.flac", "b.flac", "c.flac")
	w.ferryIn(t, titles...)
	w.read(t, "preview/Bare")
	must(t, w.Pair("preview/Bare", ferry, []int{0, 1, model.NotPart}))
	w.idle(t, "preview/Bare")
	return w
}

// storedThere asks for the preview with the album there, as its row offers it,
// stores it and returns the files it took with their titles.
func (w *waitWorld) storedThere(t *testing.T, mode prepare.PreviewMode) map[string]string {
	t.Helper()
	const folder = "preview/Bare"
	there := w.rowOf(t, folder).There
	if there == nil || there.Release != ferry {
		t.Fatalf("the row offers no album there: %+v, problem %q", there, w.row(t, folder).Problem)
	}
	must(t, w.AskPreview(folder, there.Release, mode, there.Folder))
	w.idle(t, folder)
	got := w.copies(t, folder)
	planned, err := w.changes.Planned(folder)
	must(t, err)
	if planned.ID == 0 {
		t.Fatalf("no preview: %q", w.row(t, folder).Problem)
	}
	must(t, w.AskStore(folder, planned.ID))
	w.idle(t, folder)
	return got
}

// stayed checks that just these files are left in the folder, with why.
func (w *waitWorld) stayed(t *testing.T, why model.ProblemKind, names ...string) {
	t.Helper()
	const folder = "preview/Bare"
	entries, err := os.ReadDir(filepath.Join(w.folders[model.RootInbox], folder))
	must(t, err)
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if !slices.Equal(got, names) {
		t.Errorf("left %v, want %v", got, names)
	}
	if row := w.row(t, folder); row.Problem.Kind != why {
		t.Errorf("problem %q, want %q", row.Problem, why)
	}
}

// Replacing the album there takes the owner's assignment; what he left out
// stays.
func TestPairReplace(t *testing.T) {
	w := thereWorld(t, "Harbour", "Open Sea")
	got := w.storedThere(t, prepare.PreviewReplace)
	if len(got) != 2 || got["a.flac"] != "Harbour" || got["b.flac"] != "Open Sea" {
		t.Errorf("copies %v", got)
	}
	w.stayed(t, model.ProblemLeftOut, "c.flac")
}

// Completing it takes of the assigned files those it lacks.
func TestPairJoin(t *testing.T) {
	w := thereWorld(t, "Harbour")
	got := w.storedThere(t, prepare.PreviewJoin)
	if len(got) != 1 || got["b.flac"] != "Open Sea" {
		t.Errorf("copies %v", got)
	}
	w.stayed(t, model.ProblemLeftJoin, "a.flac", "c.flac")
}

// Reading for another release keeps the saved assignment, also when that
// fails: it holds until a new one is saved.
func TestPairKeptWhileReading(t *testing.T) {
	const folder, unknown = "preview/Bare", "33333333-2222-3333-4444-555555555555"
	w := pairWorld(t, folder, "a.flac", "b.flac", "c.flac")
	w.previewed(t, folder, 0, 1, model.NotPart)

	must(t, w.AskPairing(folder, unknown))
	w.idle(t, folder)
	if view, err := w.Pairing(folder); err != nil || view.State != PairFailed {
		t.Fatalf("%+v %v", view.State, err)
	}
	if row := w.rowOf(t, folder); !row.Paired {
		t.Errorf("the assignment is gone: %+v", row)
	}

	// Asked for its release again, the page shows the choice.
	view := w.read(t, folder)
	if !slices.Equal(view.Chosen, []int{0, 1, model.NotPart}) {
		t.Errorf("chosen %v", view.Chosen)
	}
	must(t, w.AskPairing(folder, unknown))
	w.idle(t, folder)

	// The preview made of it still leaves its file out.
	w.storedLeaving(t, folder, "c.flac")
}

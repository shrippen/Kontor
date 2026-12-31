package inbox

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const (
	foggy   = "22222222-3333-4444-5555-666666666666" // one disc, one track
	twoDisc = "33333333-4444-5555-6666-777777777777" // two discs of one track
	byAnn   = `"artist-credit":[{"name":"Ann","artist":{"id":"a","name":"Ann"}}]`
)

func disc(n, track string) string {
	return `{"position":` + n + `,"track-count":1,"tracks":[{"id":"t` + n + `","position":1,"number":"1","title":"` + track + `","recording":{"id":"r` + n + `","title":"` + track + `"},` + byAnn + `}]}`
}

// fogWorld holds one sure album, searched, and nothing of it in the library.
func fogWorld(t *testing.T, folder string, adopt bool) *waitWorld {
	t.Helper()
	w := fogSearched(t, folder, adopt)
	served(t, w.Service)
	return w
}

// fogSearched is fogWorld with a queue nobody serves yet.
func fogSearched(t *testing.T, folder string, adopt bool) *waitWorld {
	t.Helper()
	w := newWait(t)
	w.answers = map[string]string{
		"/release":            `{"releases":[{"id":"` + foggy + `","score":100,"title":"Fog","date":"2001","track-count":1,` + byAnn + `}]}`,
		"/release/" + foggy:   `{"id":"` + foggy + `","title":"Fog","date":"2001",` + byAnn + `,"media":[` + disc("1", "One") + `]}`,
		"/release/" + twoDisc: `{"id":"` + twoDisc + `","title":"Fog","date":"2002",` + byAnn + `,"media":[` + disc("1", "One") + `,` + disc("2", "Two") + `]}`,
	}
	file := filepath.Join(w.folders[model.RootInbox], folder, "01.flac")
	testkit.Audio(t, file, model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}, "TRACKNUMBER": {"1"}})
	if adopt {
		must(t, change.Libraries{model.MusicLibrary: w.changes}.Adopt(model.MusicLibrary))
	}
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	// Searched before any preview, whose time has whole seconds.
	row := w.row(t, folder)
	row.Searched = time.Now().Add(-time.Minute)
	must(t, w.matches.Set(row))
	if !takes(row, w.rules.Sure) && folder == "auto/Fog" {
		t.Fatalf("not a sure album: %+v", row)
	}
	return w
}

// quietNow is a time at which a folder just written is quiet.
func quietNow() time.Time { return time.Now().Add(time.Minute) }

// audioIn counts the audio files of the library.
func (w *waitWorld) audioIn(t *testing.T) (n int) {
	t.Helper()
	_ = filepath.WalkDir(w.folders[model.RootLibrary], func(path string, d fs.DirEntry, err error) error {
		if err == nil && filepath.Ext(path) == ".flac" {
			n++
		}
		return nil
	})
	return n
}

// arrange brings a world with one searched album into a state.
type arrange = func(t *testing.T, w *waitWorld, folder string)

func changed(set func(f *model.Found)) arrange {
	return func(t *testing.T, w *waitWorld, folder string) {
		f := w.row(t, folder)
		set(&f)
		must(t, w.matches.Set(f))
	}
}

func tried(state model.ChangeState) arrange {
	return func(t *testing.T, w *waitWorld, folder string) { stored(t, w.log, folder, state) }
}

func inLibrary(album model.Album) arrange {
	return func(t *testing.T, w *waitWorld, _ string) { must(t, w.albums.Put([]model.Entry{{Album: album}})) }
}

// closedLane takes the right to look into the lane of the folder.
func closedLane(t *testing.T, w *waitWorld, folder string) {
	testkit.Close(t, filepath.Join(w.folders[model.RootInbox], path.Dir(folder)))
}

func closedInbox(t *testing.T, w *waitWorld, _ string) { testkit.Close(t, w.folders[model.RootInbox]) }

// best is the release a row stands for, one added where the search found none.
func best(f *model.Found) *model.Candidate {
	if len(f.Candidates) == 0 {
		f.Candidates = []model.Candidate{{ReleaseID: foggy, Match: 99}}
	}
	return &f.Candidates[0]
}

func writtenTo(t *testing.T, w *waitWorld, folder string) {
	now := time.Now()
	must(t, os.Chtimes(filepath.Join(w.folders[model.RootInbox], folder, "01.flac"), now, now))
}

func shutInLibrary(t *testing.T, w *waitWorld, _ string) {
	must(t, w.albums.SetShut(model.Shut{"Ann (old)"}))
}

// state is one state an album in the inbox may be in.
type state struct {
	name    string
	arrange arrange
	pass    bool    // a pass imports it
	button  bool    // the button stores it
	why     Warning // excused: why the button may, though a pass does not
	release string  // of the preview; foggy if empty
	unkept  bool    // the library was never adopted
	user    bool    // needs a user who can be refused
	loud    bool    // the pass comes before the folder is quiet
	folder  string  // set by the test: the lane under test
}

// states are all of them, with who takes the album in each.
func states() []state {
	return []state{
		{name: "sure", pass: true, button: true},
		{name: "below sure", arrange: changed(func(f *model.Found) { best(f).Match = 0.5 }), button: true, why: doubtUnsure},
		{name: "told by sound only", arrange: changed(func(f *model.Found) { best(f).Untold = true }), button: true, why: doubtUnsure},
		{name: "found by the wider search only", arrange: changed(func(f *model.Found) { best(f).Wide = true }), button: true, why: doubtUnsure},
		// A pass searches a moved folder first, and then imports it.
		{name: "moved, not searched", arrange: changed(func(f *model.Found) { f.Tries = unsearched }), pass: true, button: true},
		{name: "written to", arrange: writtenTo, loud: true},
		{name: "several albums", arrange: changed(func(f *model.Found) { f.Albums = []model.Group{{Name: "a", Files: "1"}, {Name: "b", Files: "2"}} })},
		{name: "damaged", arrange: changed(func(f *model.Found) { f.Damaged = []model.Damaged{{File: "01.flac", What: model.Cut}} })},
		{name: "lacking", arrange: changed(func(f *model.Found) { best(f).Missing = 1 })},
		{name: "lacking a disc, typed", arrange: changed(func(f *model.Found) { f.Candidates = nil }), release: twoDisc},
		{name: "failed", arrange: changed(func(f *model.Found) { f.Problem = model.FolderProblem{Kind: model.ProblemImport, Text: "no space"} })},
		{name: "target taken", arrange: changed(func(f *model.Found) {
			f.Problem, f.Existing = model.FolderProblem{Kind: model.ProblemImport, Text: "taken"}, "Ann/x"
		})},
		{name: "release in the library", arrange: inLibrary(model.Album{Folder: "Ann/Old", ReleaseID: foggy})},
		{name: "name in the library", arrange: inLibrary(model.Album{Folder: "Ann/Old", Artist: "Ann", Title: "Fog"})},
		{name: "import undone", arrange: tried(model.StateUndone)},
		{name: "import done", arrange: tried(model.StateApplied)},
		{name: "import hung", arrange: tried(model.StateRunning)},
		{name: "library folder shut", arrange: shutInLibrary},
		{name: "library not adopted", unkept: true},
		{name: "lane shut", arrange: closedLane, user: true},
		{name: "inbox shut", arrange: closedInbox, user: true},
	}
}

// in is the state of an album in a lane, with who takes it there.
func (s state) in(lane string) state {
	s.folder = lane + "/Fog"
	if s.release == "" {
		s.release = foggy
	}
	if lane == prepare.BootlegLane {
		s.release = "" // as it is (E-03)
	}

	s.button = s.button && (lane == autoLane || lane == previewLane)
	if lane != autoLane {
		s.pass, s.why = false, doubtLane
	}
	return s
}

// check holds the pass and the button against what the state expects.
func (s state) check(t *testing.T) {
	run := func(t *testing.T) {
		if got := s.passes(t); got != s.pass {
			t.Errorf("a pass imports: %v", got)
		}
		got := s.stores(t)
		if got != s.button {
			t.Errorf("the button stores: %v", got)
		}
		if got && !s.pass && excused[s.why] == "" {
			t.Error("the button stores what a pass leaves, with no reason excused")
		}
	}
	if s.user {
		testkit.AsUser(t, run)
		return
	}
	run(t)
}

// world is a fresh one for the state, not yet brought into it.
func (s state) world(t *testing.T) *waitWorld { return fogWorld(t, s.folder, !s.unkept) }

// passes says whether a pass imports the album, with no preview of the owner.
func (s state) passes(t *testing.T) bool {
	t.Helper()
	w := s.world(t)
	if s.arrange != nil {
		s.arrange(t, w, s.folder)
	}

	now := quietNow()
	if s.loud {
		now = time.Now()
	}
	_ = w.Pass(context.Background(), now, AlsoImport) // it fails on what is shut
	return w.audioIn(t) > 0
}

// stores says whether the button stores the preview the owner saw before.
func (s state) stores(t *testing.T) bool {
	t.Helper()
	w := s.world(t)
	must(t, w.previewLocked(context.Background(), w.row(t, s.folder), ask{wish: wish{previewWish: previewWish{Release: s.release}}}))
	planned, err := w.changes.Planned(s.folder)
	must(t, err)
	if planned.ID == 0 {
		t.Fatalf("no preview: %q", w.row(t, s.folder).Problem)
	}
	if s.arrange != nil {
		s.arrange(t, w, s.folder)
	}

	plans := []Plan{{Folder: s.folder, ID: planned.ID}}
	if taken, _, err := w.AskCleanStores(plans); err == nil && taken > 0 {
		_ = w.storeAll(context.Background(), plans) // it fails on what is shut
	}
	return w.audioIn(t) > 0
}

// Over every lane and state, the one button for all stores no album a pass
// leaves, but for a reason excused with why. A pass takes from auto only, the
// button from auto and preview only.
func TestButtonAsPass(t *testing.T) {
	t.Parallel() // beside TestWatchWaitsQuiet, which waits as long
	for _, lane := range []string{autoLane, previewLane, waitLane, prepare.BootlegLane} {
		for _, s := range states() {
			t.Run(lane+"/"+s.name, func(t *testing.T) { s.in(lane).check(t) })
		}
	}

	// A preview of the owner holds the folder from a pass, and is what the button stores.
	t.Run("previewed", func(t *testing.T) {
		w := fogWorld(t, "auto/Fog", true)
		must(t, w.previewLocked(context.Background(), w.row(t, "auto/Fog"), ask{wish: wish{previewWish: previewWish{Release: foggy}}}))
		must(t, w.Pass(context.Background(), quietNow(), AlsoImport))
		if w.audioIn(t) != 0 || excused[doubtPreviewed] == "" {
			t.Error("a pass imports a previewed folder")
		}
	})
}

// A preview a job found written past is stale for the row, and so "Vorschau
// für Gewählte" makes a new one.
func TestPreviewManyAfterWrite(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	must(t, w.previewLocked(context.Background(), w.row(t, "preview/Fog"), ask{wish: wish{previewWish: previewWish{Release: foggy}}}))
	planned, err := w.changes.Planned("preview/Fog")
	must(t, err)
	if taken, _, err := w.AskPreviews([]string{"preview/Fog"}); err != nil || taken != 0 {
		t.Fatalf("a current preview: %d taken, %v", taken, err)
	}

	w.orders.write("preview/Fog", planned.ID)
	if taken, _, err := w.AskPreviews([]string{"preview/Fog"}); err != nil || taken != 1 {
		t.Errorf("a stale preview: %d taken, %v", taken, err)
	}
}

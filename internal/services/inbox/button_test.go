package inbox

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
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
	served(t, w.Service)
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

func closed(sub string) arrange {
	return func(t *testing.T, w *waitWorld, _ string) {
		testkit.Close(t, filepath.Join(w.folders[model.RootInbox], sub))
	}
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
	folder  string  // auto/Fog if empty
	release string  // of the preview; foggy if empty
	unkept  bool    // the library was never adopted
	user    bool    // needs a user who can be refused
	loud    bool    // the pass comes before the folder is quiet
}

// states are all of them, with who takes the album in each.
func states() []state {
	return []state{
		{name: "sure", pass: true, button: true},
		{name: "outside auto", folder: "preview/Fog", button: true, why: doubtLane},
		{name: "below sure", arrange: changed(func(f *model.Found) { f.Candidates[0].Match = 0.5 }), button: true, why: doubtUnsure},
		{name: "told by sound only", arrange: changed(func(f *model.Found) { f.Candidates[0].Untold = true }), button: true, why: doubtUnsure},
		// A pass searches a moved folder first, and then imports it.
		{name: "moved, not searched", arrange: changed(func(f *model.Found) { f.Tries = unsearched }), pass: true, button: true},
		{name: "written to", arrange: writtenTo, loud: true},
		{name: "several albums", arrange: changed(func(f *model.Found) { f.Albums = []model.Group{{Name: "a", Files: "1"}, {Name: "b", Files: "2"}} })},
		{name: "damaged", arrange: changed(func(f *model.Found) { f.Damaged = []model.Damaged{{File: "01.flac", What: model.Cut}} })},
		{name: "lacking", arrange: changed(func(f *model.Found) { f.Candidates[0].Missing = 1 })},
		{name: "lacking a disc, typed", arrange: changed(func(f *model.Found) { f.Candidates = nil }), release: twoDisc},
		{name: "failed", arrange: changed(func(f *model.Found) { f.Problem = "import: no space" })},
		{name: "target taken", arrange: changed(func(f *model.Found) { f.Problem, f.Existing = "import: taken", "Ann/x" })},
		{name: "release in the library", arrange: inLibrary(model.Album{Folder: "Ann/Old", ReleaseID: foggy})},
		{name: "name in the library", arrange: inLibrary(model.Album{Folder: "Ann/Old", Artist: "Ann", Title: "Fog"})},
		{name: "import undone", arrange: tried(model.StateUndone)},
		{name: "import done", arrange: tried(model.StateApplied)},
		{name: "import hung", arrange: tried(model.StateRunning)},
		{name: "library folder shut", arrange: shutInLibrary},
		{name: "library not adopted", unkept: true},
		{name: "lane shut", arrange: closed("auto"), user: true},
		{name: "inbox shut", arrange: closed("."), user: true},
	}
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
	must(t, w.previewLocked(context.Background(), w.row(t, s.folder), s.release, PreviewAdd, ""))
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

// Over every state, the one button for all stores no album a pass leaves,
// but for a reason excused with why.
func TestButtonAsPass(t *testing.T) {
	for _, s := range states() {
		if s.folder == "" {
			s.folder = "auto/Fog"
		}
		if s.release == "" {
			s.release = foggy
		}
		t.Run(s.name, func(t *testing.T) {
			check := func(t *testing.T) {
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
				testkit.AsUser(t, check)
				return
			}
			check(t)
		})
	}

	// A preview of the owner holds the folder from a pass, and is what the button stores.
	t.Run("previewed", func(t *testing.T) {
		w := fogWorld(t, "auto/Fog", true)
		must(t, w.previewLocked(context.Background(), w.row(t, "auto/Fog"), foggy, PreviewAdd, ""))
		must(t, w.Pass(context.Background(), quietNow(), AlsoImport))
		if w.audioIn(t) != 0 || excused[doubtPreviewed] == "" {
			t.Error("a pass imports a previewed folder")
		}
	})
}

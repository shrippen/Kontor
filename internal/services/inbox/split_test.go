package inbox

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

const mix = "preview/Mix"

// mixWorld is a service with a mixed folder that was searched; its queue
// takes asks but the worker is held, so a test runs them itself.
type mixWorld struct {
	*Service
	changes *repos.Changes
	db      *sql.DB
}

func splitRules(t *testing.T) *paths.Rules {
	t.Helper()
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// newMix makes preview/Mix: two titles of Fog (one with lyrics), one of Sea
// in a disc folder with a picture, and a cover of no album.
func newMix(t *testing.T) mixWorld {
	t.Helper()
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"releases":[]}`)) }))
	t.Cleanup(mb.Close)
	d := testkit.Database(t)

	folders := testkit.Folders(t)
	log := repos.NewChanges(d)
	changes := change.New(log, repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	if err := (change.Libraries{model.MusicLibrary: changes}).Adopt(model.MusicLibrary); err != nil {
		t.Fatal(err)
	}
	s := New(folders, testkit.Unpaced(musicbrainz.New(mb.URL, "test")), nil, changes, repos.NewMatches(d), repos.NewAlbums(d), Rules{Paths: splitRules(t), Sure: 95, Quiet: 30 * time.Second}, jobs.New())
	w := mixWorld{s, log, d}

	for name, album := range map[string]string{"01.flac": "Fog", "02.flac": "Fog", "CD2/01.flac": "Sea"} {
		w.audio(t, name, model.Tags{"ALBUM": {album}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {album + " " + name[len(name)-7:len(name)-5]}})
	}
	for _, name := range []string{"01.lrc", "CD2/back.txt", "cover.jpg"} {
		w.write(t, mix+"/"+name)
	}
	w.search(t)
	served(t, s)
	return w
}

func (w mixWorld) audio(t *testing.T, name string, tags model.Tags) {
	t.Helper()
	abs := filepath.Join(w.folders[model.RootInbox], mix, name)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	testkit.Audio(t, abs, tags)
}

func (w mixWorld) write(t *testing.T, rel string) {
	t.Helper()
	abs := filepath.Join(w.folders[model.RootInbox], rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(rel), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (w mixWorld) search(t *testing.T) map[string]model.Found {
	t.Helper()
	if err := w.Pass(context.Background(), time.Now().Add(time.Minute), OnlySearch); err != nil {
		t.Fatal(err)
	}
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (w mixWorld) run(t *testing.T) {
	t.Helper()
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	w.runSeen(t, w.seen(found[mix]))
}

// runSeen does the split the owner saw as seen.
func (w mixWorld) runSeen(t *testing.T, seen string) {
	t.Helper()
	if err := w.takeAsked(context.Background(), ask{kind: askSplit, folder: mix, seen: seen}); err != nil {
		t.Fatal(err)
	}
}

func (w mixWorld) inbox(t *testing.T) map[string]string {
	t.Helper()
	return testkit.Tree(t, w.folders[model.RootInbox])
}

// checkSearched checks that each new folder is searched for itself, with
// no import held against it, and the old one without audio is gone.
func (w mixWorld) checkSearched(t *testing.T) {
	t.Helper()
	found := w.search(t)
	for folder, files := range map[string]int{"preview/Mix - Fog": 3, "preview/Mix - Sea": 2} {
		f, ok := found[folder]
		if !ok || f.Files != files || f.Problem != "" || len(f.Albums) != 1 {
			t.Fatalf("%s: %+v %v", folder, f, ok)
		}
		if id, _, err := w.changes.Tried(folder); err != nil || id != 0 {
			t.Errorf("%s: tried %d %v", folder, id, err)
		}
	}
	if _, ok := found[mix]; ok {
		t.Error("the old folder without audio is still listed")
	}
}

func (w mixWorld) checkFiles(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(w.folders[model.RootInbox], name)); err != nil {
			t.Error(err)
		}
	}
}

// The owner is shown each album with its folder and what stays; after the
// split each folder is searched for itself and can be stored, and the split
// can still be taken back.
func TestSplit(t *testing.T) {
	w := newMix(t)
	before := w.inbox(t)

	shown, err := w.ShowSplit(mix)
	if err != nil {
		t.Fatal(err)
	}
	want := []SplitPart{{Name: "Fog", Tracks: 2, To: "inbox/preview/Mix - Fog"}, {Name: "Sea", Tracks: 1, To: "inbox/preview/Mix - Sea"}}
	if !slices.Equal(shown.Parts, want) || !slices.Equal(shown.Stays, []string{"cover.jpg"}) {
		t.Errorf("shown %+v", shown)
	}
	if err := w.AskSplit(mix, shown.Seen); err != nil {
		t.Fatal(err)
	}
	w.run(t)
	w.checkSearched(t)
	w.checkFiles(t, "preview/Mix/cover.jpg", "preview/Mix - Fog/01.lrc", "preview/Mix - Sea/CD2/01.flac", "preview/Mix - Sea/CD2/back.txt")

	p, err := w.Preview(context.Background(), "preview/Mix - Sea", "", model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Service.changes.Apply(p.Change.ID); err != nil {
		t.Errorf("store a split folder: %v", err)
	}

	// The split is the first change. The import took a file of it away, so
	// that one is taken back first.
	list, err := w.changes.List(10)
	if err != nil || len(list) != 2 {
		t.Fatalf("changes %v %v", list, err)
	}
	if _, err := w.Service.changes.Undo(list[1].ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("undo of the split before the import: %v", err)
	}
	for _, id := range []int64{p.Change.ID, list[1].ID} {
		if _, err := w.Service.changes.Undo(id); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.inbox(t); !maps.Equal(got, before) {
		t.Errorf("inbox differs after undo: %v", got)
	}
	if found := w.search(t); len(found) != 1 || found[mix].Files != 6 {
		t.Errorf("searches after undo: %v", found)
	}
}

// A file that came after the search, and a folder that is there already,
// stop the split before anything moves.
func TestSplitRefusesAtRun(t *testing.T) {
	w := newMix(t)
	w.write(t, mix+"/late.jpg")
	before := w.inbox(t)
	w.run(t)
	if got := w.inbox(t); !maps.Equal(got, before) {
		t.Errorf("changed folder moved: %v", got)
	}

	// The job's own check, against the row the owner saw.
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.split(context.Background(), found[mix]); !errors.Is(err, ErrMoved) {
		t.Errorf("split: %v, want ErrMoved", err)
	}

	w = newMix(t)
	w.write(t, "preview/Mix - Sea/else.txt")
	before = w.inbox(t)
	w.run(t)
	if got := w.inbox(t); !maps.Equal(got, before) {
		t.Errorf("onto a folder that is there: %v", got)
	}
	if found, _ := w.matches.All(); !strings.Contains(found[mix].Problem, change.ErrOccupied.Error()) {
		t.Errorf("problem %q", found[mix].Problem)
	}
}

// An album that came, and was searched, after the page was shown is not
// split off unseen: neither when the owner says yes nor when the job runs.
func TestSplitOnlyWhatWasShown(t *testing.T) {
	w := newMix(t)
	shown, err := w.ShowSplit(mix)
	if err != nil {
		t.Fatal(err)
	}
	w.audio(t, "09.flac", model.Tags{"ALBUM": {"Sky"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"Late"}})
	w.search(t)
	before := w.inbox(t)

	if err := w.AskSplit(mix, shown.Seen); !errors.Is(err, ErrMoved) {
		t.Errorf("ask: %v, want ErrMoved", err)
	}
	w.runSeen(t, shown.Seen)
	if got := w.inbox(t); !maps.Equal(got, before) {
		t.Errorf("split all the same: %v", got)
	}
}

// While an import of what stayed in the old folder stands, the undo of the
// split is refused: the albums would come back to a folder that counts as
// imported.
func TestSplitUndoAfterRestImported(t *testing.T) {
	w := newMix(t)
	w.run(t)
	list, err := w.changes.List(1)
	if err != nil || len(list) != 1 {
		t.Fatalf("changes %v %v", list, err)
	}
	importing(t, w.changes, mix, model.StateApplied)
	before := w.inbox(t)

	if _, err := w.Service.changes.Undo(list[0].ID); !errors.Is(err, change.ErrChanged) {
		t.Errorf("undo: %v, want ErrChanged", err)
	}
	if got := w.inbox(t); !maps.Equal(got, before) {
		t.Errorf("moved: %v", got)
	}
}

// A file name that is not UTF-8 is stored altered; the folder still counts
// as unchanged. No such file is made: some file systems refuse it.
func TestSplitNameNotUTF8(t *testing.T) {
	w := newMix(t)
	now := []model.Group{{Name: "Fog", Tracks: 1, Files: model.JoinNames([]string{"01.flac", "H\xfc\xfclle.jpg"}), Stays: "\xe4.txt"}}
	if err := w.matches.Set(model.Found{Folder: mix, Albums: now}); err != nil {
		t.Fatal(err)
	}
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	if stored := found[mix].Albums; slices.Equal(stored, now) || !slices.Equal(asStored(stored), asStored(now)) {
		t.Errorf("stored %+v, now %+v", stored, now)
	}
}

// Nothing is shown or queued for a folder of one album, with a preview
// waiting, with an import that stands, onto a listed folder or while the
// read-only switch is on.
func TestSplitRefused(t *testing.T) {
	refused := func(t *testing.T, s *Service, want error) {
		t.Helper()
		if _, err := s.ShowSplit(mix); !errors.Is(err, want) {
			t.Errorf("show: %v, want %v", err, want)
		}
		if err := s.AskSplit(mix, ""); !errors.Is(err, want) {
			t.Errorf("ask: %v, want %v", err, want)
		}
		if s.queue.Busy(askSplit, mix) {
			t.Error("a split is queued")
		}
	}

	w := newMix(t)
	previewing(t, w.Service, mix)
	refused(t, w.Service, ErrNoShelve)

	w = newMix(t)
	importing(t, w.changes, mix, model.StateApplied)
	refused(t, w.Service, ErrNoShelve)

	w = newMix(t)
	if err := w.matches.Set(model.Found{Folder: "preview/Mix - Fog"}); err != nil {
		t.Fatal(err)
	}
	refused(t, w.Service, change.ErrOccupied)

	w = newMix(t)
	if err := w.matches.Set(model.Found{Folder: mix, Albums: []model.Group{{Name: "Fog", Tracks: 3}}}); err != nil {
		t.Fatal(err)
	}
	refused(t, w.Service, ErrNoSplit)

	w = newMix(t)
	w.queue = jobs.New() // not served
	refused(t, w.Service, ErrReadOnly)
}

// A search made before the files of each album were kept gets them.
func TestSplitFilesAdded(t *testing.T) {
	w := newMix(t)
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	old := found[mix]
	old.Albums = []model.Group{{Name: "Fog", Tracks: 2}, {Name: "Sea", Tracks: 1}}
	if err := w.matches.Set(old); err != nil {
		t.Fatal(err)
	}

	if f := w.search(t)[mix]; !divisible(f) || !f.Searched.Equal(old.Searched) {
		t.Errorf("row %+v", f)
	}
}

// Folder names are cleaned by the owner's replacements, and two that are
// alike, case aside, are numbered.
func TestSplitTargets(t *testing.T) {
	s := &Service{rules: Rules{Paths: splitRules(t)}}
	got := s.targets(mix, []model.Group{{Name: "AC/DC"}, {Name: "ac_dc"}, {Name: "Ac_Dc"}})
	want := []string{"preview/Mix - AC_DC", "preview/Mix - ac_dc (2)", "preview/Mix - Ac_Dc (3)"}
	for i, place := range got {
		if place.Rel != want[i] {
			t.Errorf("%d: %q, want %q", i, place.Rel, want[i])
		}
	}
}

// Of a name too long the old folder's part is cut, not the album's.
func TestSplitTargetsLong(t *testing.T) {
	s := &Service{rules: Rules{Paths: splitRules(t)}}
	for _, size := range []int{190, 200, 210} {
		got := s.targets("preview/"+strings.Repeat("m", size), []model.Group{{Name: "Fog"}, {Name: "fog"}, {Name: strings.Repeat("s", 300)}})
		for i, end := range []string{"m - Fog", "m - fog (2)", "m - sss"} {
			name := path.Base(got[i].Rel)
			if len(name) > 200 || !strings.Contains(name, end) {
				t.Errorf("%d: %d bytes, %q", size, len(name), name)
			}
		}
	}
}

// A run that stops leaves the folders as they are, also while their files are
// summed up for a split or a replacement.
func TestSumsStop(t *testing.T) {
	w := newMix(t)
	found, err := w.matches.All()
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(w.folders[model.RootLibrary], "Ann/Old")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "1.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := w.inbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := w.split(ctx, found[mix]); !errors.Is(err, context.Canceled) {
		t.Errorf("split: %v", err)
	}
	if _, err := w.prep.replacing(ctx, model.Change{Folder: "Ann/New"}, "Ann/Old"); !errors.Is(err, context.Canceled) {
		t.Errorf("replace: %v", err)
	}
	if got := w.inbox(t); !maps.Equal(got, before) {
		t.Errorf("moved: %v", got)
	}
}

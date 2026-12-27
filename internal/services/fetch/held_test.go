package fetch_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/fetch"
)

func (r *rig) sources() map[string]string {
	r.t.Helper()
	out, err := repos.NewMatches(r.db).Sources()
	check(r.t, err)
	return out
}

// A key in the address of an album is not kept: it would go to MusicBrainz.
func TestSourceKeepsNoKey(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "source", "https://example.org/album?id=7&token=hunter2#x")
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadDone)
	const want = "https://example.org/album?id=7"
	if got.Note.Source != want || r.sources()["Ann - Fog"] != want {
		t.Errorf("%q, %v", got.Note.Source, r.sources())
	}
}

// A plugin that names no address leaves the one the owner gave.
func TestSourceOfOwnerStays(t *testing.T) {
	r := newRig(t, "one")
	r.write("one", "source", "")
	check(t, repos.NewMatches(r.db).SetSource("Ann - Fog", "https://example.org/mine"))
	r.start("", fetch.Fetching)
	r.queue()
	r.ended(model.DownloadDone)
	if r.sources()["Ann - Fog"] != "https://example.org/mine" {
		t.Error(r.sources())
	}
}

// interrupted is a held download as a crash in "hand over anyway" leaves it.
func interrupted(t *testing.T, folder string) *rig {
	t.Helper()
	r := newRig(t, "one")
	r.music("one", 1)
	r.start("", fetch.Fetching)
	r.queue()
	r.ended(model.DownloadHeld)
	r.stop()
	r.stop = func() {}
	_, err := r.db.Exec("UPDATE downloads SET state = ?, folder = ?", model.DownloadRunning, folder)
	check(t, err)
	r.write("one", "fail", "gone")
	return r
}

// A crash before the files are in the inbox keeps them for the owner.
func TestCrashBeforeLanding(t *testing.T) {
	for _, folder := range []string{"auto/Ann - Fog", ""} { // noted already, or not yet
		r := interrupted(t, folder)
		r.start("", fetch.Fetching)
		got := r.ended(model.DownloadHeld)
		if !got.CanHand || !slices.Contains(kinds(got), model.FlawCount) || slices.Contains(kinds(got), model.FlawHandover) != (folder != "") {
			t.Fatalf("%+v", got)
		}
		check(t, r.s.Hand(got.ID))
		if got := r.ended(model.DownloadDone); got.Folder != "auto/Ann - Fog" || !there(r.inbox("Ann - Fog", "01.flac")) {
			t.Errorf("%+v", got)
		}
	}
}

// A crash after that does not fetch the album a second time.
func TestCrashAfterLanding(t *testing.T) {
	for _, staged := range []bool{true, false} {
		r := interrupted(t, "auto/Ann - Fog")
		staging := filepath.Join(r.config, "staging", "1")
		check(t, os.MkdirAll(filepath.Dir(r.inbox("x")), 0o755))
		check(t, os.CopyFS(r.inbox("Ann - Fog"), os.DirFS(staging)))
		if !staged {
			check(t, os.RemoveAll(staging))
		}
		r.start("", fetch.Fetching)
		got := r.ended(model.DownloadDone)
		if got.Folder != "auto/Ann - Fog" || there(r.inbox("Ann - Fog (2)")) || there(staging) || r.sources()["Ann - Fog"] == "" {
			t.Errorf("staged %v: %+v, %v", staged, got, r.sources())
		}
	}
}

// Another album of that name in the inbox is not taken for this one.
func TestCrashBesideOther(t *testing.T) {
	r := interrupted(t, "auto/Ann - Fog")
	check(t, os.MkdirAll(r.inbox("Ann - Fog"), 0o755))
	check(t, os.WriteFile(r.inbox("Ann - Fog", "01.flac"), []byte("other"), 0o644))
	r.start("", fetch.Fetching)
	if got := r.ended(model.DownloadHeld); !got.CanHand || got.Folder != "" {
		t.Errorf("%+v", got)
	}
}

// What failed the check stays while a later plugin fails too.
func TestHeldThenBroken(t *testing.T) {
	r := newRig(t, "a", "b")
	r.music("a", 1)
	r.write("b", "fail", "no luck")
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadHeld)
	if !got.CanHand || got.Note.Held != "a" || !slices.Equal(r.staged(), []string{"1/01.flac", "1/cover.jpg"}) {
		t.Fatalf("%+v, %v", got, r.staged())
	}
}

// Of two flawed deliveries the first stays, unless it cannot be handed over.
func TestHeldTwice(t *testing.T) {
	for _, c := range []struct {
		first int
		held  string
	}{{1, "a"}, {0, "b"}} {
		r := newRig(t, "a", "b")
		r.music("a", c.first)
		r.music("b", 1)
		r.start("", fetch.Fetching)
		r.queue()
		got := r.ended(model.DownloadHeld)
		if !got.CanHand || got.Note.Held != c.held || !slices.Equal(r.staged(), []string{"1/01.flac", "1/cover.jpg"}) {
			t.Errorf("%+v, %v", got, r.staged())
		}
	}
}

// staged are the files below the staging folder.
func (r *rig) staged() []string {
	r.t.Helper()
	var out []string
	root := os.DirFS(filepath.Join(r.config, "staging"))
	check(r.t, fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			out = append(out, path)
		}
		return err
	}))
	return out
}

// What is ordered is what the hit has, but no more than was wished for.
func TestOrderQuality(t *testing.T) {
	for _, c := range []struct {
		wished  model.Quality
		claimed string
		want    string
	}{
		{"", "hires", "hires"}, {"", "", "lossless"},
		{"lossless", "hires", "lossless"}, {"hires", "lossless", "lossless"}, {"hires", "", "hires"}, {"lossy", "lossless", "lossy"},
	} {
		r := newRig(t, "one")
		r.write("one", "releases", strings.Replace(fog, `"lossless"`, `"`+c.claimed+`"`, 1))
		r.start("", fetch.Fetching)
		r.wish(c.wished)
		r.ended(model.DownloadDone)
		asked, err := os.ReadFile(filepath.Join(r.plugin("one"), "data", "requests"))
		check(t, err)
		if !strings.Contains(string(asked), `"quality":"`+c.want+`","dir"`) {
			t.Errorf("%+v: %s", c, asked)
		}
	}
}

// A setting too long is refused, and nothing is changed.
func TestLongSetting(t *testing.T) {
	r := newRig(t, "one")
	r.start(key, fetch.Fetching)
	check(t, r.s.Save("one", map[string]string{"client": "mine", "pass": password}))
	if err := r.s.Save("one", map[string]string{"client": "other", "pass": strings.Repeat("x", 5000)}); !errors.Is(err, fetch.ErrLong) {
		t.Error(err)
	}
	if fields := r.view().Plugins[0].Fields; fields[0].Value != "mine" || !fields[1].Set {
		t.Errorf("%+v", fields)
	}
}

// A new try starts empty: what an earlier one held goes, also if the new
// one brings nothing.
func TestRetryDropsHeld(t *testing.T) {
	r := newRig(t, "one")
	r.music("one", 1)
	r.start("", fetch.Fetching)
	r.queue()
	got := r.ended(model.DownloadHeld)
	r.write("one", "wait", "")
	check(t, r.s.Retry(got.ID))
	r.loading()
	if !slices.Equal(r.staged(), []string{"1-new/01.flac", "1-new/cover.jpg"}) {
		t.Error(r.staged())
	}
}

// Each plugin is asked for what its own hit has.
func TestOrderPerPlugin(t *testing.T) {
	r := newRig(t, "a", "b")
	r.music("a", 1)
	r.write("a", "releases", strings.Replace(fog, "lossless", "hires", 1))
	r.start("", fetch.Fetching)
	r.queue()
	r.ended(model.DownloadDone)
	asked, err := os.ReadFile(filepath.Join(r.plugin("b"), "data", "requests"))
	check(t, err)
	if !strings.Contains(string(asked), `"quality":"lossless","dir"`) {
		t.Errorf("%s", asked)
	}
}

// secondLoads is a download with the files of a held while b loads.
func secondLoads(t *testing.T) *rig {
	t.Helper()
	r := newRig(t, "a", "b")
	r.music("a", 1)
	r.write("b", "wait", "")
	r.start("", fetch.Fetching)
	r.queue()
	r.until("b loads", func(fetch.View) bool {
		return there(filepath.Join(r.config, "staging", "1", "01.flac")) && there(filepath.Join(r.config, "staging", "1-new", "02.flac"))
	})
	return r
}

// stillHeld checks that what a brought is held with its reason once b has
// failed, and that a was not asked again.
func (r *rig) stillHeld() {
	r.t.Helper()
	got := r.ended(model.DownloadHeld)
	want := []model.FlawKind{model.FlawCount, model.FlawPlugin}
	if !got.CanHand || got.Note.Held != "a" || got.Note.Source == "" || !slices.Equal(kinds(got), want) || !slices.Equal(r.staged(), []string{"1/01.flac", "1/cover.jpg"}) {
		r.t.Errorf("%+v, %v", got, r.staged())
	}
	asked, err := os.ReadFile(filepath.Join(r.plugin("a"), "data", "requests"))
	check(r.t, err)
	if n := strings.Count(string(asked), `"cmd":"fetch"`); n != 1 {
		r.t.Errorf("a was asked %d times", n)
	}
}

func TestPauseKeepsHeld(t *testing.T) {
	r := secondLoads(t)
	check(t, r.s.Pause(1))
	r.write("a", "fail", "gone")
	r.write("b", "fail", "gone")
	check(t, r.s.Resume(1))
	r.stillHeld()
}

func TestRestartKeepsHeld(t *testing.T) {
	r := secondLoads(t)
	r.stop()
	r.stop = func() {}
	r.write("a", "fail", "gone")
	r.write("b", "fail", "gone")
	r.start("", fetch.Fetching)
	r.stillHeld()
}

// Until the start has sorted out what ran before, a click could undo what it
// finds: neither a pause nor a handover is taken.
func TestNothingBeforeSettled(t *testing.T) {
	r := interrupted(t, "auto/Ann - Fog")
	r.build("", fetch.Fetching)
	if err := r.s.Pause(1); !errors.Is(err, fetch.ErrNotNow) {
		t.Error("pause:", err)
	}
	_, err := r.db.Exec("UPDATE downloads SET state = ?, folder = ''", model.DownloadHeld)
	check(t, err)
	if err := r.s.Hand(1); !errors.Is(err, fetch.ErrNotNow) {
		t.Error("hand over:", err)
	}
}

// A copy of the database put back does not know the last downloads: files that
// wait of one stay when its number would come again.
func TestRestoredKeepsStaged(t *testing.T) {
	r := newRig(t, "one")
	r.music("one", 1)
	r.start("", fetch.Fetching)
	r.queue()
	r.ended(model.DownloadHeld)
	r.stop()
	r.stop = func() {}
	_, err := r.db.Exec("DELETE FROM downloads; DELETE FROM sqlite_sequence WHERE name = 'downloads'")
	check(t, err)

	r.start("", fetch.Fetching)
	r.queue()
	if got := r.ended(model.DownloadHeld); got.ID != 2 || !slices.Contains(r.staged(), "1/01.flac") {
		t.Errorf("number %d, %v", got.ID, r.staged())
	}
}

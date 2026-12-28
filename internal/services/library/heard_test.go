package library_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// baseName prints a file as its name.
type baseName struct{}

func (baseName) Print(_ context.Context, file string) (string, time.Duration, error) {
	return filepath.Base(file), time.Minute, nil
}

// hearing knows another song for the files in other, and fails with err.
type hearing struct {
	other map[string]bool
	err   error
	bad   map[string]bool // files the service fails for
	asked []string
	calls int
}

func (h *hearing) Identify(_ context.Context, print string, _ time.Duration) ([]model.SoundHit, error) {
	h.calls++
	if h.bad[print] {
		return nil, errors.New("error 5")
	}
	if h.err != nil {
		return nil, h.err
	}
	h.asked = append(h.asked, print)
	if !h.other[print] {
		return nil, nil
	}
	rec := model.SoundRecording{ID: "heard-" + print, Title: "Open Sea", Artists: []string{"Bo"}}
	return []model.SoundHit{{Score: 0.99, Recordings: []model.SoundRecording{rec}}}, nil
}

func (w world) check(t *testing.T, at time.Time, want int) {
	t.Helper()
	if n, err := w.library.CheckTags(context.Background(), at); n != want || err != nil {
		t.Fatalf("asked %d albums, %v; want %d", n, err, want)
	}
}

func (w world) heard(t *testing.T) []model.Misheard {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	var out []model.Misheard
	for _, h := range hints {
		if h.Kind == model.HintSound {
			out = append(out, h.Heard...)
		}
	}
	return out
}

func (w world) song(t *testing.T, rel, title string) {
	t.Helper()
	w.audio(t, rel, model.Tags{"ALBUM": {filepath.Dir(rel)}, "ARTIST": {"Ann"}, "TITLE": {title},
		model.TagRecordingID: {"id-" + title}})
}

// The albums heard as something else are hinted; a file is asked about again
// once it changes or after months, and nothing without the finder.
func TestCheckTags(t *testing.T) {
	w := newWorld(t)
	w.song(t, "Ann/Fog/1.flac", "Fog")
	w.song(t, "Ann/Fog/2.flac", "Rain")
	w.scan(t, library.Result{Albums: 1, Read: 1})
	now := time.Now()
	w.check(t, now, 0) // switched off

	finder := &hearing{other: map[string]bool{"2.flac": true}}
	w.library.UseSound(baseName{}, finder)
	w.check(t, now, 1)
	found := w.heard(t)
	if len(found) != 1 || found[0].Title != "Rain" || found[0].Artist != "Ann" || found[0].Heard.Title != "Open Sea" {
		t.Fatalf("%+v", found)
	}
	w.check(t, now, 0) // nothing is due

	// Another service on the same database knows what was asked.
	again := &hearing{}
	first := w.library
	w.library = library.New(w.albums, repos.NewMark(w.db), w.folders, nil)
	w.library.UseSound(baseName{}, again)
	w.check(t, now.Add(time.Hour), 0)

	// A changed file only is asked about; its hint is gone at once.
	w.song(t, "Ann/Fog/2.flac", "Open Sea")
	w.library = first // the one that can scan
	w.library.UseSound(baseName{}, again)
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if found = w.heard(t); len(found) != 0 {
		t.Errorf("of the old file: %+v", found)
	}
	w.check(t, now.Add(48*time.Hour), 1)
	if fmt.Sprint(again.asked) != "[2.flac]" {
		t.Error("asked:", again.asked)
	}

	again.asked = nil
	w.check(t, now.Add(200*24*time.Hour), 1)
	if len(again.asked) != 2 {
		t.Error("after months:", again.asked)
	}
}

// A failure of the service ends the night; what was not answered stays due.
func TestCheckTagsFail(t *testing.T) {
	w := newWorld(t)
	w.song(t, "Ann/Fog/1.flac", "Fog")
	w.scan(t, library.Result{Albums: 1, Read: 1})
	now := time.Now()

	finder := &hearing{err: model.ErrKeyRefused}
	w.library.UseSound(baseName{}, finder)
	if n, err := w.library.CheckTags(context.Background(), now); n != 0 || !errors.Is(err, model.ErrKeyRefused) {
		t.Fatal(n, err)
	}
	finder.err = nil
	w.check(t, now, 1)
}

// A night has its share of albums, also over a restart.
func TestCheckTagsNight(t *testing.T) {
	w := newWorld(t)
	const share = 100
	for i := range share + 2 {
		w.song(t, fmt.Sprintf("Ann/%03d/1.flac", i), "Fog")
	}
	w.scan(t, library.Result{Albums: share + 2, Read: share + 2})
	finder := &hearing{}
	w.library.UseSound(baseName{}, finder)
	now := time.Now()
	w.check(t, now, share)
	w.check(t, now.Add(time.Hour), 0)
	w.check(t, now.Add(24*time.Hour), 2)
}

// A hidden album stays away while the same is heard in it.
func TestHideHeard(t *testing.T) {
	w := newWorld(t)
	w.song(t, "Ann/Fog/1.flac", "Fog")
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.library.UseSound(baseName{}, &hearing{other: map[string]bool{"1.flac": true}})
	now := time.Now()
	w.check(t, now, 1)

	if err := w.library.HideHeard("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	if n, err := w.library.HiddenHeard(); n != 1 || err != nil || len(w.heard(t)) != 0 {
		t.Error("hidden:", n, err, w.heard(t))
	}
	w.check(t, now.Add(200*24*time.Hour), 1)
	if len(w.heard(t)) != 0 {
		t.Error("back after the same answer")
	}
	if err := w.library.ShowHeard(); err != nil || len(w.heard(t)) != 1 {
		t.Error("shown:", err)
	}
}

// locked prints like fpcalc: a file that cannot be opened has no print, and,
// if quiet, no error either.
type locked struct{ quiet bool }

func (l locked) Print(_ context.Context, file string) (string, time.Duration, error) {
	opened, err := os.Open(file)
	if err != nil && l.quiet {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	opened.Close()
	return filepath.Base(file), time.Minute, nil
}

func (w world) lock(t *testing.T, rel string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(w.path(rel), mode); err != nil {
		t.Fatal(err)
	}
}

// Albums that cannot be checked do not hold up the others: they wait some
// days and go to the end of the line.
func TestCheckTagsUnreadable(t *testing.T) {
	w := newWorld(t)
	const share = 100
	for i := range share + 1 {
		w.song(t, fmt.Sprintf("Ann/%03d/1.flac", i), "Fog")
	}
	w.scan(t, library.Result{Albums: share + 1, Read: share + 1})
	for i := range share {
		w.lock(t, fmt.Sprintf("Ann/%03d/1.flac", i), 0)
	}
	finder := &hearing{}
	w.library.UseSound(locked{}, finder)
	now := time.Now()
	w.check(t, now, 1)
	w.check(t, now.Add(24*time.Hour), 0) // not yet again

	for i := range share {
		w.lock(t, fmt.Sprintf("Ann/%03d/1.flac", i), 0o644)
	}
	w.check(t, now.Add(5*24*time.Hour), share)
}

// A file without a print that cannot be read is not "nothing against it": it is
// tried again after days.
func TestCheckTagsNoPrint(t *testing.T) {
	w := newWorld(t)
	w.song(t, "Ann/Fog/1.flac", "Fog")
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.lock(t, "Ann/Fog/1.flac", 0)
	finder := &hearing{}
	w.library.UseSound(locked{quiet: true}, finder)
	now := time.Now()
	w.check(t, now, 0)

	w.lock(t, "Ann/Fog/1.flac", 0o644)
	w.check(t, now.Add(5*24*time.Hour), 1)
	if len(finder.asked) != 1 {
		t.Error("asked:", finder.asked)
	}
}

// A night tries no more than three times its share of albums.
func TestCheckTagsTries(t *testing.T) {
	w := newWorld(t)
	const share, tries = 100, 300
	for i := range tries + 1 {
		w.song(t, fmt.Sprintf("Ann/%03d/1.flac", i), "Fog")
	}
	w.scan(t, library.Result{Albums: tries + 1, Read: tries + 1})
	for i := range tries {
		w.lock(t, fmt.Sprintf("Ann/%03d/1.flac", i), 0)
	}
	w.library.UseSound(locked{}, &hearing{})
	now := time.Now()
	w.check(t, now, 0)
	w.check(t, now.Add(time.Hour), 0) // also after a restart
	w.check(t, now.Add(24*time.Hour), 1)
}

// songs makes albums of one song each, the file named as its album.
func (w world) songs(t *testing.T, n int) {
	t.Helper()
	for i := range n {
		w.song(t, fmt.Sprintf("Ann/%d/%d.flac", i, i), "Fog")
	}
	w.scan(t, library.Result{Albums: n, Read: n})
}

// A file that leads out of the library is noted and does not end the night.
func TestCheckTagsLinkOut(t *testing.T) {
	w := newWorld(t)
	w.songs(t, 2)
	outside := filepath.Join(t.TempDir(), "0.flac")
	testkit.Audio(t, outside, model.Tags{"TITLE": {"Fog"}})
	if err := errors.Join(os.Remove(w.path("Ann/0/0.flac")), os.Symlink(outside, w.path("Ann/0/0.flac"))); err != nil {
		t.Fatal(err)
	}
	finder := &hearing{}
	w.library.UseSound(baseName{}, finder)
	now := time.Now()
	w.check(t, now, 1)
	w.check(t, now.Add(time.Hour), 0) // noted, not due again
}

// A failure of the service for one file is noted, and the night goes on.
func TestCheckTagsOneFails(t *testing.T) {
	w := newWorld(t)
	w.songs(t, 3)
	finder := &hearing{bad: map[string]bool{"0.flac": true}}
	w.library.UseSound(baseName{}, finder)
	now := time.Now()
	w.check(t, now, 2)
	finder.bad, finder.calls = nil, 0
	w.check(t, now.Add(time.Hour), 0)
	w.check(t, now.Add(5*24*time.Hour), 1)
	if finder.calls != 1 {
		t.Error("calls:", finder.calls)
	}
}

// An album the service fails for in every file does not keep the next one waiting.
func TestCheckTagsAlbumFails(t *testing.T) {
	const tracks = 15 // more than fail before the first are due again
	w := newWorld(t)
	finder := &hearing{bad: map[string]bool{}}
	for i := range tracks {
		name := fmt.Sprintf("%02d.flac", i)
		finder.bad[name] = true
		w.audio(t, "Ann/A/"+name, model.Tags{"ALBUM": {"A"}, "ARTIST": {"Ann"}, "TITLE": {"Song"}, "TRACKNUMBER": {strconv.Itoa(i + 1)}})
	}
	w.audio(t, "Ann/B/good.flac", model.Tags{"ALBUM": {"B"}, "ARTIST": {"Ann"}, "TITLE": {"Song"}})
	w.scan(t, library.Result{Albums: 2, Read: 2})
	w.library.UseSound(baseName{}, finder)

	now := time.Now()
	for night := range tracks {
		if n, _ := w.library.CheckTags(context.Background(), now.Add(time.Duration(night)*24*time.Hour)); n == 1 {
			return
		}
	}
	t.Errorf("the other album is not asked about in %d nights", tracks)
}

// An outage ends the night after a few files; only those are noted.
func TestCheckTagsOutage(t *testing.T) {
	w := newWorld(t)
	w.songs(t, 5)
	down := errors.New("status 503")
	finder := &hearing{err: down}
	w.library.UseSound(baseName{}, finder)
	now := time.Now()
	if n, err := w.library.CheckTags(context.Background(), now); n != 0 || !errors.Is(err, down) || finder.calls != 3 {
		t.Fatal(n, err, finder.calls)
	}
	finder.err = nil
	w.check(t, now.Add(time.Hour), 2)
}

// A refused key ends the night at once and notes nothing.
func TestCheckTagsRefused(t *testing.T) {
	w := newWorld(t)
	w.songs(t, 2)
	finder := &hearing{err: model.ErrKeyRefused}
	w.library.UseSound(baseName{}, finder)
	now := time.Now()
	if n, err := w.library.CheckTags(context.Background(), now); n != 0 || !errors.Is(err, model.ErrKeyRefused) || finder.calls != 1 {
		t.Fatal(n, err, finder.calls)
	}
	finder.err = nil
	w.check(t, now.Add(time.Hour), 2)
}

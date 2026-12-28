package albumcare_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/settings"
)

const loudWait = time.Minute

// deaf is ffmpeg that cannot read the files whose name ends like these.
type deaf struct {
	albumcare.Meter
	unread, stop string
}

func (d deaf) Measure(ctx context.Context, file string) (model.Loudness, error) {
	if d.stop != "" {
		return model.Loudness{}, errors.New(d.stop)
	}
	if d.unread != "" && strings.HasSuffix(file, d.unread) {
		return model.Loudness{Unknown: true}, nil
	}
	return d.Meter.Measure(ctx, file)
}

// loudEditing is an editable world with tones: the albums are named by folder
// and hold these files, without loudness tags.
func loudEditing(t *testing.T, how deaf, albums map[string][]string) world {
	t.Helper()
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	w := editable(t)
	total := 0
	for folder, names := range albums {
		for i, name := range names {
			w.tone(t, folder+"/"+name, 300+100*i, model.Tags{"ALBUM": {folder}, "ALBUMARTIST": {"Ann"}, "TITLE": {name}})
		}
		total++
	}
	how.Meter = meter
	queue, runs := jobs.New(), jobs.New()
	w.library.UseMeter(how, -18, plan.TagRules{}, queue)
	w.library.UseRuns(repos.NewChanges(w.db), runs) // writing goes through them
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	for _, one := range []*jobs.Queue{queue, runs} {
		go func() { one.Serve(ctx); done <- struct{}{} }()
		for !one.Serving() {
			time.Sleep(time.Millisecond)
		}
	}
	t.Cleanup(func() { stop(); <-done; <-done })
	w.scan(t, library.Result{Albums: total, Read: total})
	return w
}

func (w world) tone(t *testing.T, rel string, hz int, tags model.Tags) {
	t.Helper()
	path := w.path(rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency="+strconv.Itoa(hz)+":duration=2", "-ac", "2", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if err := taglib.WriteTags(path, tags, 0); err != nil {
		t.Fatal(err)
	}
}

// sound is a hash of the decoded samples of a file.
func (w world) sound(t *testing.T, rel string) string {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", w.path(rel), "-map", "0:a", "-f", "md5", "-").Output()
	if err != nil {
		t.Fatal(rel, err)
	}
	return string(out)
}

func (w world) tagsAt(t *testing.T, rel string) model.Tags {
	t.Helper()
	tags, err := taglib.ReadTags(w.path(rel))
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

// sounds are those of several files.
func (w world) sounds(t *testing.T, files []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range files {
		out[f] = w.sound(t, f)
	}
	return out
}

// loudSettled waits until the run is over.
func (w world) loudSettled(t *testing.T) albumcare.LoudRun {
	t.Helper()
	for deadline := time.Now().Add(loudWait); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if run := w.library.LoudStatus(); !run.Measuring && !run.Writing {
			return run
		}
	}
	t.Fatal("the run does not end")
	return albumcare.LoudRun{}
}

func (w world) hinted(t *testing.T) (folders []string) {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == model.HintLoudness {
			folders = append(folders, h.Card.Folder)
		}
	}
	return folders
}

// Two albums are proposed, measured into previews that change nothing,
// written, and can be taken back one by one.
func TestLoudnessRun(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac", "2.opus"}, "Ann/Sea": {"1.mp3"}})
	if got := w.hinted(t); len(got) != 2 {
		t.Fatalf("proposed: %v", got)
	}
	files := []string{"Ann/Fog/1.flac", "Ann/Fog/2.opus", "Ann/Sea/1.mp3"}
	before := w.sounds(t, files)

	if err := w.library.AskAllLoudness(); err != nil {
		t.Fatal(err)
	}
	run := w.loudSettled(t)
	if run.Err != nil || run.Count(albumcare.LoudReady) != 2 || run.Done != 3 || run.Total != 3 {
		t.Fatalf("measured: %+v", run)
	}
	if got := w.tagsAt(t, "Ann/Fog/1.flac"); got["REPLAYGAIN_TRACK_GAIN"] != nil {
		t.Fatalf("a preview wrote: %v", got)
	}

	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	if run = w.loudSettled(t); run.Count(albumcare.LoudWritten) != 2 || run.Err != nil {
		t.Fatalf("written: %+v", run)
	}
	w.checkGains(t)
	if got := w.sounds(t, files); !maps.Equal(got, before) {
		t.Errorf("the sound changed: %v, was %v", got, before)
	}
	if got := w.hinted(t); len(got) != 0 {
		t.Errorf("still proposed: %v", got)
	}

	// Each album was a change of its own.
	if w.count(t, "changes WHERE state = 'applied' AND run > 0") != 2 {
		t.Error("no changes of one run")
	}

	w.undoRun(t)
}

// checkGains looks for the tags each format takes.
func (w world) checkGains(t *testing.T) {
	t.Helper()
	flac, opus := w.tagsAt(t, "Ann/Fog/1.flac"), w.tagsAt(t, "Ann/Fog/2.opus")
	for _, name := range []string{"REPLAYGAIN_TRACK_GAIN", "REPLAYGAIN_TRACK_PEAK", "REPLAYGAIN_ALBUM_GAIN", "REPLAYGAIN_ALBUM_PEAK"} {
		if len(flac[name]) != 1 {
			t.Errorf("flac lacks %s: %v", name, flac)
		}
	}
	if len(opus["R128_TRACK_GAIN"]) != 1 || len(opus["R128_ALBUM_GAIN"]) != 1 || opus["REPLAYGAIN_TRACK_GAIN"] != nil {
		t.Errorf("opus: %v", opus)
	}
}

// undoRun is "Rückgängig" for both albums: the files are without values again.
func (w world) undoRun(t *testing.T) {
	t.Helper()
	changes := change.New(repos.NewChanges(w.db), repos.NewMark(w.db), apply.New(w.folders, apply.Writable), w.folders)
	made, err := changes.OfRun(1)
	if err != nil || len(made) != 2 {
		t.Fatal(made, err)
	}
	for _, c := range made {
		if _, err := changes.Undo(c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.tagsAt(t, "Ann/Fog/1.flac"); got["REPLAYGAIN_TRACK_GAIN"] != nil || len(w.hinted(t)) != 2 {
		t.Errorf("not back: %v %v", got, w.hinted(t))
	}
}

// Right values are left alone, and no second run starts meanwhile.
func TestLoudnessAgain(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}})
	ask := func() albumcare.LoudRun {
		if err := w.library.AskLoudness([]string{"Ann/Fog"}); err != nil {
			t.Fatal(err)
		}
		return w.loudSettled(t)
	}
	ask()
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)

	if run := ask(); run.Count(albumcare.LoudSame) != 1 {
		t.Errorf("again: %+v", run)
	}
	if err := w.library.AskLoudWrite(); !errors.Is(err, albumcare.ErrNoLoud) {
		t.Error("nothing to write:", err)
	}
	if err := w.library.AskLoudness(nil); !errors.Is(err, albumcare.ErrNoLoud) {
		t.Error("no album:", err)
	}
	if err := w.library.AskLoudness([]string{"Ann/No"}); model.KindOf(err) != model.KindNotFound {
		t.Error("unknown album:", err)
	}
}

// A file ffmpeg cannot read leaves the album without its value, and says why.
func TestLoudnessUnread(t *testing.T) {
	w := loudEditing(t, deaf{unread: "2.flac"}, map[string][]string{"Ann/Fog": {"1.flac", "2.flac"}})
	if err := w.library.AskLoudness([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	run := w.loudSettled(t)
	if got := run.Albums[0]; got.State != albumcare.LoudReady || len(got.Unread) != 1 || got.Unread[0] != "2.flac" {
		t.Fatalf("%+v", got)
	}
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	one, two := w.tagsAt(t, "Ann/Fog/1.flac"), w.tagsAt(t, "Ann/Fog/2.flac")
	if len(one["REPLAYGAIN_TRACK_GAIN"]) != 1 || one["REPLAYGAIN_ALBUM_GAIN"] != nil || two["REPLAYGAIN_TRACK_GAIN"] != nil {
		t.Errorf("tags: %v %v", one, two)
	}
}

// A failure of ffmpeg itself ends the run and is told.
func TestLoudnessBroken(t *testing.T) {
	w := loudEditing(t, deaf{stop: "gone"}, map[string][]string{"Ann/Fog": {"1.flac"}})
	if err := w.library.AskLoudness([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	if run := w.loudSettled(t); run.Err == nil || run.Count(albumcare.LoudReady) != 0 {
		t.Errorf("%+v", run)
	}
}

// slow measures until the run is stopped.
type slow struct{ began chan struct{} }

func (s slow) Measure(ctx context.Context, _ string) (model.Loudness, error) {
	close(s.began)
	<-ctx.Done()
	return model.Loudness{}, ctx.Err()
}

func TestLoudnessStop(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}})
	began := make(chan struct{})
	queue := jobs.New()
	w.library.UseMeter(slow{began}, -18, plan.TagRules{}, queue)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go queue.Serve(ctx)

	if err := w.library.AskLoudness([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	<-began
	if err := w.library.AskLoudness([]string{"Ann/Fog"}); !errors.Is(err, albumcare.ErrLoudBusy) {
		t.Error("a second run:", err)
	}
	w.library.StopLoudness()
	if run := w.loudSettled(t); run.Err != nil || run.Albums[0].State != albumcare.LoudUnmeasured {
		t.Errorf("%+v", run)
	}
}

// later measures until a file of the second folder, there once stops the run.
type later struct {
	albumcare.Meter
	began chan struct{}
	once  *sync.Once
}

func (l later) Measure(ctx context.Context, file string) (out model.Loudness, err error) {
	if strings.Contains(file, "Rain") {
		first := false
		l.once.Do(func() { first = true })
		if first {
			close(l.began)
			<-ctx.Done()
			return out, ctx.Err()
		}
	}
	return l.Meter.Measure(ctx, file)
}

// The rest of a stopped run is measured; what was measured keeps its preview.
func TestLoudnessRest(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}, "Ann/Rain": {"1.flac"}})
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	began, queue := make(chan struct{}), jobs.New()
	w.library.UseMeter(later{meter, began, &sync.Once{}}, -18, plan.TagRules{}, queue)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go queue.Serve(ctx)

	if err := w.library.AskLoudness([]string{"Ann/Fog", "Ann/Rain"}); err != nil {
		t.Fatal(err)
	}
	<-began
	w.library.StopLoudness()
	run := w.loudSettled(t)
	if run.Count(albumcare.LoudReady) != 1 || run.Count(albumcare.LoudUnmeasured) != 1 {
		t.Fatalf("%+v", run.Albums)
	}
	kept := run.Albums[0].Change

	if err := w.library.AskLoudRest(); err != nil {
		t.Fatal(err)
	}
	run = w.loudSettled(t)
	if run.Count(albumcare.LoudReady) != 2 || run.Albums[0].Change != kept || run.Done != 1 || run.Total != 1 {
		t.Errorf("%d/%d %+v", run.Done, run.Total, run.Albums)
	}
	if err := w.library.AskLoudRest(); !errors.Is(err, albumcare.ErrNoLoud) {
		t.Error("nothing left:", err)
	}
}

// The owner's tag rules win over the new values.
func TestLoudnessRules(t *testing.T) {
	w := loudEditing(t, deaf{}, map[string][]string{"Ann/Fog": {"1.flac"}})
	rules, err := plan.NewTagRules(settings.Tags{Ignore: []string{"REPLAYGAIN_ALBUM_GAIN"}})
	if err != nil {
		t.Fatal(err)
	}
	meter, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	queue := jobs.New()
	w.library.UseMeter(meter, -18, rules, queue)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go queue.Serve(ctx)

	if err := w.library.AskLoudness([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	w.loudSettled(t)
	if got := w.tagsAt(t, "Ann/Fog/1.flac"); got["REPLAYGAIN_ALBUM_GAIN"] != nil || len(got["REPLAYGAIN_TRACK_GAIN"]) != 1 {
		t.Errorf("tags: %v", got)
	}
}

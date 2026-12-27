package library_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/services/library"
)

func ffmpegRun(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command(ffmpeg.Program, append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

// noise writes pink noise, its own on each of two channels: all highs there are.
func noise(t *testing.T, path, seconds string, out ...string) {
	t.Helper()
	side := func(seed string) string { return "anoisesrc=color=pink:r=44100:a=0.3:d=" + seconds + ":s=" + seed }
	args := []string{"-f", "lavfi", "-i", side("7"), "-f", "lavfi", "-i", side("9"), "-filter_complex", "amerge=inputs=2"}
	ffmpegRun(t, append(append(args, out...), path)...)
}

func spectrum(t *testing.T) *ffmpeg.Client {
	t.Helper()
	client, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skip(err)
	}
	return client
}

// An edge is measured to within half a band; an encoder's falls at least this far.
const (
	edgeRoom  = 300
	leastFall = 55.0
)

// near says whether a measure has its edge where it is expected: -1 anywhere,
// 0 nowhere.
func near(got model.Cutoff, edge int) bool {
	switch edge {
	case -1:
		return got.Hz != 0
	case 0:
		return got.Hz == 0
	}
	return got.Hz >= edge-edgeRoom && got.Hz <= edge+edgeRoom
}

// cutoffCase is a file, how long it is said to be, and what is to be measured.
type cutoffCase struct {
	name    string
	make    func() string
	rate    int
	length  time.Duration
	suspect bool
	edge    int // Hz; 0: not told
}

// cutoffCases makes the files in dir as they are asked for.
func cutoffCases(t *testing.T, dir string) []cutoffCase {
	t.Helper()
	at := func(name string) string { return dir + "/" + name }
	noise(t, at("real.flac"), "60")
	lossy := func(name string, coder ...string) string {
		ffmpegRun(t, append(append([]string{"-i", at("real.flac")}, coder...), at(name))...)
		return at(name)
	}
	mp3 := lossy("128.mp3", "-c:a", "libmp3lame", "-b:a", "128k")
	back := func(from, name string, out ...string) func() string {
		return func() string {
			ffmpegRun(t, append(append([]string{"-i", from}, out...), at(name))...)
			return at(name)
		}
	}
	old := "lowpass=f=5000,lowpass=f=9000"
	// A dark old recording with a tone at -80 dBFS: the line frequency of a
	// television, or the pilot of FM radio.
	whistled := func(name, hz string) func() string {
		return func() string {
			dark := "[0]lowpass=f=3000,lowpass=f=3000,lowpass=f=5000[d];[1]volume=-62dB[w];[d][w]amix=normalize=0"
			ffmpegRun(t, "-i", at("real.flac"), "-f", "lavfi", "-i", "sine=r=44100:d=60:f="+hz, "-filter_complex", dark, at(name))
			return at(name)
		}
	}
	short := func(name, seconds string) func() string {
		return func() string {
			ffmpegRun(t, "-i", mp3, "-t", seconds, at(name))
			return at(name)
		}
	}

	return []cutoffCase{
		{"real", func() string { return at("real.flac") }, 44100, time.Minute, false, -1},
		{"mp3 128", back(mp3, "a.flac"), 44100, time.Minute, true, 17000},
		{"mp3 192", back(lossy("192.mp3", "-c:a", "libmp3lame", "-b:a", "192k"), "b.flac"), 44100, time.Minute, true, 19100},
		// LAME cuts just below 20.5 kHz here, where the filters of CDs begin.
		{"mp3 320", back(lossy("320.mp3", "-c:a", "libmp3lame", "-b:a", "320k"), "c.flac"), 44100, time.Minute, true, 20450},
		// V0 has no low-pass: missed.
		{"mp3 V0", back(lossy("v0.mp3", "-c:a", "libmp3lame", "-q:a", "0"), "w.flac"), 44100, time.Minute, false, -1},
		// Where AAC cuts differs between versions of ffmpeg.
		{"aac 128", back(lossy("128.m4a", "-c:a", "aac", "-b:a", "128k"), "d.flac"), 44100, time.Minute, true, -1},
		{"mp3 as alac", back(mp3, "e.m4a", "-c:a", "alac"), 44100, time.Minute, true, 17000},
		{"mp3 as wav", back(mp3, "e.wav"), 44100, time.Minute, true, 16900},
		{"mp3 24 bit", back(mp3, "f.flac", "-sample_fmt", "s32", "-bits_per_raw_sample", "24"), 44100, time.Minute, true, 17000},
		{"mp3 mono", back(mp3, "g.flac", "-ac", "1"), 44100, time.Minute, true, 17000},
		{"mp3 48 kHz", back(mp3, "h.flac", "-ar", "48000"), 48000, time.Minute, true, 17000},
		{"mp3 96 kHz", back(mp3, "i.flac", "-ar", "96000"), 96000, time.Minute, true, 17000},
		{"real 48 kHz", back(at("real.flac"), "j.flac", "-ar", "48000"), 48000, time.Minute, false, -1},
		{"real 96 kHz", back(at("real.flac"), "k.flac", "-ar", "96000"), 96000, time.Minute, false, -1},
		{"mp3 quiet", back(mp3, "l.flac", "-af", "volume=-25dB"), 44100, time.Minute, true, 17000},
		{"real quiet", back(at("real.flac"), "m.flac", "-af", "volume=-25dB"), 44100, time.Minute, false, -1},
		{"mp3 near silent", back(mp3, "n.flac", "-af", "volume=-50dB"), 44100, time.Minute, false, 0},
		{"old recording", back(at("real.flac"), "o.flac", "-af", old), 44100, time.Minute, false, -1},
		{"whistle 15625", whistled("t.flac", "15625"), 44100, time.Minute, false, -1},
		{"whistle 15734", whistled("u.flac", "15734"), 44100, time.Minute, false, -1},
		{"pilot 19000", whistled("v.flac", "19000"), 44100, time.Minute, false, -1},
		{"CD filter 20.5", back(at("real.flac"), "x.flac", "-af", "firequalizer=gain='if(lt(f,20500),0,-120)':delay=0.05:accuracy=5"), 44100, time.Minute, false, -1},
		{"silence", func() string {
			ffmpegRun(t, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "30", at("p.flac"))
			return at("p.flac")
		}, 44100, 30 * time.Second, false, 0},
		{"mp3 4 s", short("q.flac", "4"), 44100, 4 * time.Second, true, 17000},
		{"mp3 1 s", short("r.flac", "1"), 44100, time.Second, false, 0},
		{"damaged", func() string {
			os.WriteFile(at("s.flac"), []byte("fLaC and nothing more"), 0o600)
			return at("s.flac")
		}, 44100, time.Minute, false, 0},
	}
}

// A lossless copy of an MP3 or AAC ends sharply; what lacks highs by itself,
// or cannot be told, does not.
func TestCutoffs(t *testing.T) {
	client, dir := spectrum(t), t.TempDir()
	at := func(name string) string { return dir + "/" + name }
	for _, c := range cutoffCases(t, dir) {
		file := c.make()
		began := time.Now()
		got, err := client.Cutoff(context.Background(), file, c.rate, c.length)
		t.Logf("%-16s %5d Hz  drop %5.1f  rest %6.1f  suspect %-5v %v", c.name, got.Hz, got.Drop, got.Rest, checks.SharpCut(got), time.Since(began).Round(time.Millisecond))
		if c.name == "damaged" && errors.Is(err, ffmpeg.ErrPartial) {
			err = nil
		}
		if err != nil || checks.SharpCut(got) != c.suspect || !near(got, c.edge) || c.suspect && got.Drop < leastFall {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}

	// A file that is not there now is measured another time.
	if _, err := client.Cutoff(context.Background(), at("away.flac"), 44100, time.Minute); err == nil {
		t.Error("away: no error")
	}
}

// measured counts the files it was asked for.
type measured struct {
	of    *ffmpeg.Client
	asked *[]string
}

func (m measured) Cutoff(ctx context.Context, file string, rate int, length time.Duration) (model.Cutoff, error) {
	*m.asked = append(*m.asked, file[strings.LastIndex(file, "/")+1:])
	return m.of.Cutoff(ctx, file, rate, length)
}

// faked puts pink noise into the library, over an MP3 if asked.
func (w world) faked(t *testing.T, rel string, lossy bool) {
	t.Helper()
	dir := t.TempDir()
	from := dir + "/real.wav"
	noise(t, from, "8")
	if lossy {
		ffmpegRun(t, "-i", from, "-b:a", "128k", dir+"/l.mp3")
		from = dir + "/l.mp3"
	}
	os.MkdirAll(w.path(rel[:strings.LastIndex(rel, "/")]), 0o755)
	ffmpegRun(t, "-i", from, "-metadata", "album=Fog", "-metadata", "album_artist=Ann", "-metadata", "title="+rel, w.path(rel))
}

func (w world) measure(t *testing.T, want int) {
	t.Helper()
	if got, err := w.library.MeasureCutoffs(context.Background()); err != nil || got != want {
		t.Fatalf("measured %d, want %d: %v", got, want, err)
	}
}

func (w world) fakes(t *testing.T) (out []model.Hint) {
	t.Helper()
	hints, err := w.library.Hints()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == model.HintFake {
			out = append(out, h)
		}
	}
	return out
}

// An album is named when most of its lossless titles are suspect; only what
// is new is measured; the owner can hide it.
func TestFakesHinted(t *testing.T) {
	client := spectrum(t)
	w := newWorld(t)
	w.faked(t, "Ann/Fog/1.flac", true)
	w.faked(t, "Ann/Fog/2.flac", true)
	w.faked(t, "Ann/Fog/3.flac", false)
	w.faked(t, "Ann/Fog/4.mp3", false)
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.measure(t, 0) // no program

	asked := []string{}
	w.library.UseSpectrum(measured{client, &asked})
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if n, err := w.library.MeasureCutoffs(stopped); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatal("stopped:", n, err)
	}
	w.measure(t, 3)
	w.measure(t, 0)
	if len(asked) != 3 {
		t.Error("asked:", asked)
	}

	found := w.fakes(t)
	if len(found) != 1 || found[0].Card.Folder != "Ann/Fog" || found[0].Fake != (model.Fake{Suspect: 2, Measured: 3, Hz: 17000}) {
		t.Fatalf("%+v", found)
	}

	// A changed file is measured anew, and the majority is gone.
	w.faked(t, "Ann/Fog/2.flac", false)
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.measure(t, 1)
	if found = w.fakes(t); len(found) != 0 {
		t.Error("mostly real:", found)
	}

	w.faked(t, "Ann/Fog/3.flac", true)
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.measure(t, 1)
	if err := w.library.HideFake("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	if n, err := w.library.HiddenFakes(); n != 1 || err != nil || len(w.fakes(t)) != 0 {
		t.Error("hidden:", n, err, w.fakes(t))
	}
	if err := w.library.ShowFakes(); err != nil || len(w.fakes(t)) != 1 {
		t.Error("shown:", err)
	}
}

type unmeasured struct{ err error }

func (u unmeasured) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	return model.Cutoff{}, u.err
}

// Without the program, and for a file that cannot be opened, nothing counts
// as done.
func TestCutoffsWait(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})

	w.library.UseSpectrum(unmeasured{ffmpeg.ErrMissing})
	if _, err := w.library.MeasureCutoffs(context.Background()); !errors.Is(err, ffmpeg.ErrMissing) {
		t.Error("missing:", err)
	}
	w.library.UseSpectrum(unmeasured{os.ErrPermission})
	w.measure(t, 0)
	w.library.UseSpectrum(unmeasured{})
	w.measure(t, 1)
}

// Writing tags leaves the sound as it was: the measure holds on.
func TestCutoffsAfterTagChange(t *testing.T) {
	w := editing(t)
	w.library.UseSpectrum(unmeasured{})
	w.measure(t, 2)
	w.retitled(t, "Second")
	w.measure(t, 0)
}

// measures finds every file like this.
type measures model.Cutoff

func (m measures) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	return model.Cutoff(m), nil
}

// sharp finds every file cut as by an encoder.
type sharp struct{}

func (sharp) Cutoff(context.Context, string, int, time.Duration) (model.Cutoff, error) {
	return model.Cutoff{Hz: 16000, Drop: 80, Rest: -80}, nil
}

// A lossless album that looks made from a lossy one does not push out a real
// lossy one by itself.
func TestTwiceFake(t *testing.T) {
	w := travel(t)
	w.tracks(t, "Ann/Fog", ".flac", 1, 2)
	w.tracks(t, "Bo/Fog", ".mp3", 1, 2)
	w.heard(t)
	if got := w.twice(t).Pairs; len(got) != 1 || got[0].Why != checks.ByLossless {
		t.Fatalf("unmeasured: %+v", got)
	}
	w.library.UseSpectrum(sharp{})
	w.measure(t, 2)
	if got := w.twice(t).Pairs; len(got) != 1 || got[0].Why != checks.ByOwner || !got[0].Either {
		t.Errorf("fake: %+v", got)
	}
	// The owner has said that this one is fine.
	if err := w.library.HideFake("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	if got := w.twice(t).Pairs; len(got) != 1 || got[0].Why != checks.ByLossless {
		t.Errorf("hidden: %+v", got)
	}
}

// losing loses the file while it is measured, and tells nothing of it.
type losing struct{ does func(file string) }

func (v losing) Cutoff(_ context.Context, file string, _ int, _ time.Duration) (model.Cutoff, error) {
	v.does(file)
	return model.Cutoff{}, nil
}

// An empty measure is only kept of a file that is still there as it was.
func TestCutoffsGone(t *testing.T) {
	for name, does := range map[string]func(string){
		"gone":       func(file string) { os.Remove(file) },
		"changed":    func(file string) { os.WriteFile(file, []byte("other"), 0o644) },
		"unreadable": func(file string) { os.Remove(file); os.Mkdir(file, 0o755) },
	} {
		w := newWorld(t)
		w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
		w.scan(t, library.Result{Albums: 1, Read: 1})
		w.library.UseSpectrum(losing{does})
		if n, err := w.library.MeasureCutoffs(context.Background()); n != 0 || err != nil {
			t.Error(name, n, err)
		}
	}
}

// A hidden album is told again once other files are there, and only those
// albums count as hidden that would be named.
func TestFakeHiddenNew(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.audio(t, "Bo/Sea/1.mp3", model.Tags{"ALBUM": {"Sea"}}) // stays, so the library is never empty
	w.scan(t, library.Result{Albums: 2, Read: 2})
	w.library.UseSpectrum(sharp{})
	w.measure(t, 1)
	hidden := func(want int, named int) {
		t.Helper()
		if n, err := w.library.HiddenFakes(); err != nil || n != want || len(w.fakes(t)) != named {
			t.Errorf("hidden %d, named %d, want %d and %d: %v", n, len(w.fakes(t)), want, named, err)
		}
	}
	if err := w.library.HideFake("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	hidden(1, 0)

	// Another album takes its place.
	os.Remove(w.path("Ann/Fog/1.flac"))
	w.audio(t, "Ann/Fog/2.flac", model.Tags{"ALBUM": {"Fog"}})
	w.scan(t, library.Result{Albums: 2, Read: 1})
	hidden(0, 0)
	w.library.UseSpectrum(measures{Hz: 17000, Drop: 75, Rest: -75})
	w.measure(t, 1)
	hidden(0, 1)

	if err := w.library.HideFake("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(w.path("Ann/Fog"))
	w.scan(t, library.Result{Albums: 1, Gone: 1})
	hidden(0, 0)
}

// Renamed files, as a move by the path rules leaves them, stay hidden.
func TestFakeHiddenRenamed(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.library.UseSpectrum(sharp{})
	w.measure(t, 1)
	if err := w.library.HideFake("Ann/Fog"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(w.path("Ann/Fog/1.flac"), w.path("Ann/Fog/01 Fog.flac")); err != nil {
		t.Fatal(err)
	}
	w.scan(t, library.Result{Albums: 1, Read: 1})
	w.measure(t, 1)
	if n, err := w.library.HiddenFakes(); n != 1 || err != nil || len(w.fakes(t)) != 0 {
		t.Error("told again:", n, err, w.fakes(t))
	}
}

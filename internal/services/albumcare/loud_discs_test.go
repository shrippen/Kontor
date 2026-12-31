package albumcare_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.senan.xyz/taglib"

	"kontor/internal/checks"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/library"
)

const albumGain = "REPLAYGAIN_ALBUM_GAIN"

// made lays a file ffmpeg makes from a source into the library.
func (w world) made(t *testing.T, rel, source string, tags model.Tags) {
	t.Helper()
	path := w.path(rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", source, "-t", "2", "-ac", "2", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if err := taglib.WriteTags(path, tags, 0); err != nil {
		t.Fatal(err)
	}
}

const (
	loudTone  = "sine=frequency=300"
	quietTone = "sine=frequency=500,volume=0.1"
	silence   = "anullsrc"
)

// discTags are those of the only track of a disc of "Fog".
func discTags(disc string, more ...string) model.Tags {
	out := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {disc}, "DISCNUMBER": {disc}, "TRACKNUMBER": {"1"}}
	for i := 0; i+1 < len(more); i += 2 {
		out[more[i]] = []string{more[i+1]}
	}
	return out
}

// loudWorld is loudEditing with files made as told.
func loudWorld(t *testing.T, how deaf, albums int, lay func(w world)) world {
	t.Helper()
	w := loudEditing(t, how, nil)
	lay(w)
	w.scan(t, library.Result{Albums: albums, Read: albums})
	return w
}

func (w world) measured(t *testing.T, folders ...string) albumcare.LoudRun {
	t.Helper()
	if err := w.library.AskLoudness(folders); err != nil {
		t.Fatal(err)
	}
	return w.loudSettled(t)
}

func (w world) loudWritten(t *testing.T) albumcare.LoudRun {
	t.Helper()
	if err := w.library.AskLoudWrite(); err != nil {
		t.Fatal(err)
	}
	return w.loudSettled(t)
}

const disc1, disc2 = "Ann/Fog/CD1/1.flac", "Ann/Fog/CD2/1.flac"

func twoDiscs(t *testing.T) world {
	return loudWorld(t, deaf{}, 2, func(w world) {
		w.made(t, disc1, loudTone, discTags("1"))
		w.made(t, disc2, quietTone, discTags("2"))
	})
}

// The discs of an album are one album: both get the same value of it, also if
// only one of them was asked for, and the run is taken back as a whole.
func TestLoudnessDiscs(t *testing.T) {
	w := twoDiscs(t)
	w.measured(t, "Ann/Fog/CD1")
	w.loudWritten(t)

	one, two := w.tagsAt(t, disc1), w.tagsAt(t, disc2)
	if len(one[albumGain]) != 1 || !slices.Equal(one[albumGain], two[albumGain]) {
		t.Errorf("album values: %v and %v", one[albumGain], two[albumGain])
	}

	w.takenBack(t)
	if one, two = w.tagsAt(t, disc1), w.tagsAt(t, disc2); one[albumGain] != nil || two[albumGain] != nil {
		t.Errorf("not back: %v %v", one, two)
	}
}

// takenBack is "take the whole run back".
func (w world) takenBack(t *testing.T) {
	t.Helper()
	if err := w.library.AskBack(1); err != nil {
		t.Fatal(err)
	}
	w.loudSettledMany(t)
}

// Without all of the album only the tracks get values; those of the album
// stay as they were.
func TestLoudnessDiscMissing(t *testing.T) {
	for name, more := range map[string][]string{
		"a total says so":      {"DISCTOTAL", "2", albumGain, "1.00 dB"},
		"a disc folder, alone": {albumGain, "1.00 dB"},
	} {
		t.Run(name, func(t *testing.T) {
			w := loudWorld(t, deaf{}, 1, func(w world) { w.made(t, disc1, loudTone, discTags("1", more...)) })
			if run := w.measured(t, "Ann/Fog/CD1"); run.Albums[0].Only != checks.DoubtMissing {
				t.Errorf("not told: %+v", run.Albums)
			}
			w.loudWritten(t)
			got := w.tagsAt(t, disc1)
			if len(got["REPLAYGAIN_TRACK_GAIN"]) != 1 || !slices.Equal(got[albumGain], []string{"1.00 dB"}) {
				t.Errorf("tags: %v", got)
			}
		})
	}
}

// If one disc cannot be written, none is.
func TestLoudnessDiscStale(t *testing.T) {
	w := twoDiscs(t)
	w.measured(t, "Ann/Fog/CD1", "Ann/Fog/CD2")
	if err := taglib.WriteTags(w.path(disc2), model.Tags{"COMMENT": {"since the preview"}}, 0); err != nil {
		t.Fatal(err)
	}
	run := w.loudWritten(t)
	if got := w.tagsAt(t, disc1); got[albumGain] != nil || run.Count(albumcare.LoudFailed) != 2 {
		t.Errorf("half written: %v, %+v", got, run)
	}
}

// A silent track and one ffmpeg cannot read count as measured, until the file
// changes.
func TestLoudnessSettled(t *testing.T) {
	for name, c := range map[string]struct {
		how    deaf
		source string
	}{
		"silent": {deaf{}, silence},
		"unread": {deaf{unread: "2.flac"}, quietTone},
	} {
		t.Run(name, func(t *testing.T) {
			w := loudWorld(t, c.how, 1, func(w world) {
				w.made(t, "Ann/Sea/1.flac", loudTone, model.Tags{"ALBUM": {"Sea"}})
				w.made(t, "Ann/Sea/2.flac", c.source, model.Tags{"ALBUM": {"Sea"}})
			})
			w.measured(t, "Ann/Sea")
			w.loudWritten(t)
			if got := w.hinted(t); len(got) != 0 {
				t.Errorf("still proposed: %v", got)
			}

			w.made(t, "Ann/Sea/2.flac", "sine=frequency=700", model.Tags{"ALBUM": {"Sea"}, "TITLE": {"new"}})
			w.scan(t, library.Result{Albums: 1, Read: 1})
			if got := w.hinted(t); len(got) != 1 {
				t.Errorf("changed, but not proposed: %v", got)
			}
		})
	}
}

// An unread file of one disc leaves all discs without a value of the album,
// and none of them proposed.
func TestLoudnessDiscUnread(t *testing.T) {
	w := loudWorld(t, deaf{unread: "CD2/1.flac"}, 2, func(w world) {
		w.made(t, disc1, loudTone, discTags("1"))
		w.made(t, disc2, quietTone, discTags("2"))
	})
	w.measured(t, "Ann/Fog/CD1")
	w.loudWritten(t)
	if got := w.tagsAt(t, disc1); len(got["REPLAYGAIN_TRACK_GAIN"]) != 1 || got[albumGain] != nil {
		t.Errorf("tags: %v", got)
	}
	if got := w.hinted(t); len(got) != 0 {
		t.Errorf("still proposed: %v", got)
	}
}

// loudSettledMany waits until the run over many albums is over.
func (w world) loudSettledMany(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(loudWait); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if w.library.Many().Stage == albumcare.StageDone {
			return
		}
	}
	t.Fatal("the run does not end")
}

// The discs of an album are written together: a run stopped, or without its
// library, once they are counts each of them.
func TestLoudnessDiscsStopped(t *testing.T) {
	for name, one := range map[string]struct {
		act  func(t *testing.T, w world)
		told string
	}{
		"stopped":     {func(_ *testing.T, w world) { w.library.StopRun() }, "1 of 1"},
		"not mounted": {func(t *testing.T, w world) { w.unmount(t) }, "1 of 1, ended"},
	} {
		t.Run(name, func(t *testing.T) {
			w := twoDiscs(t)
			w.measured(t, "Ann/Fog/CD1")
			w.atChange(2, func() error { one.act(t, w); return nil })
			w.loudWritten(t)
			w.loudSettledMany(t)
			for _, disc := range []string{disc1, disc2} {
				if got := w.tagsAt(t, disc); len(got[albumGain]) != 1 {
					t.Errorf("%s is not written: %v", disc, got)
				}
			}
			if got := told(w.library.Many()); got != one.told {
				t.Errorf("told as %s, want %s", got, one.told)
			}
		})
	}
}

// leaving is a writer after whose last step the library goes.
type leaving struct {
	*apply.Writer
	left *int // steps
	gone func()
}

// Sum is the last a change asks of a step.
func (l leaving) Sum(at model.Place) (string, error) {
	sum, err := l.Writer.Sum(at)
	if *l.left--; *l.left == 0 {
		l.gone()
	}
	return sum, err
}

// A library that goes before the last disc is read again leaves the album
// written all the same.
func TestLoudnessDiscsGoneUnread(t *testing.T) {
	w := twoDiscs(t)
	at, left := w.folders[model.RootLibrary], 4 // two steps for each disc
	w.useWriter(leaving{apply.New(w.folders, apply.Writable), &left, func() {
		if err := os.Rename(at, at+"-away"); err != nil {
			t.Error(err)
		}
	}})
	w.library.UseChanges(w.changes, served(t))
	cuttable(t, w.runs(t))
	w.measured(t, "Ann/Fog/CD1")
	w.loudWritten(t)
	w.loudSettledMany(t)
	if got := told(w.library.Many()); got != "1 of 1, ended" || left != 0 {
		t.Errorf("told as %s, %d steps left", got, left)
	}
}

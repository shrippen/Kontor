package library_test

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/fpcalc"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
)

// chromaprint takes prints with the Chromaprint of ffmpeg, as fpcalc would
// with its own; it counts the files it was asked for.
type chromaprint struct{ asked *[]string }

func (c chromaprint) Raw(ctx context.Context, file string) ([]uint32, time.Duration, error) {
	*c.asked = append(*c.asked, filepath.Base(file))
	raw, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", file, "-t", "30", "-ac", "1", "-f", "chromaprint", "-fp_format", "raw", "-").Output()
	if err != nil {
		return nil, 0, nil // cannot be decoded
	}
	items := make([]uint32, len(raw)/4)
	for i := range items {
		items[i] = binary.NativeEndian.Uint32(raw[4*i:])
	}
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", file).Output()
	if err != nil {
		return nil, 0, err
	}
	length, err := time.ParseDuration(strings.TrimSpace(string(out)) + "s")
	return items, length, err
}

// song writes a WAV of chords that follow the seed.
func song(t *testing.T, path string, seed uint64) {
	t.Helper()
	const rate, seconds = 11025, 30
	r := rand.New(rand.NewPCG(seed, seed))
	samples := make([]byte, 0, 2*rate*seconds)
	var tones [3]float64
	for i := range rate * seconds {
		if i%(rate/2) == 0 {
			for n := range tones {
				tones[n] = 220 * math.Pow(2, float64(r.IntN(36))/12)
			}
		}
		sum := 0.0
		for _, hz := range tones {
			sum += math.Sin(2 * math.Pi * hz * float64(i) / rate)
		}
		samples = binary.LittleEndian.AppendUint16(samples, uint16(int16(sum*6000)))
	}

	header := []byte("RIFF....WAVEfmt ")
	binary.LittleEndian.PutUint32(header[4:], uint32(36+len(samples)))
	for _, v := range []uint32{16, 1 | 1<<16, rate, 2 * rate, 2 | 16<<16} {
		header = binary.LittleEndian.AppendUint32(header, v)
	}
	header = binary.LittleEndian.AppendUint32(append(header, "data"...), uint32(len(samples)))
	if err := os.WriteFile(path, append(header, samples...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// encoded puts a song of the seed into the library in the format of its name.
func (w world) encoded(t *testing.T, rel string, seed uint64, album, artist, kind string, args ...string) {
	t.Helper()
	wav := filepath.Join(t.TempDir(), "song.wav")
	song(t, wav, seed)
	if err := os.MkdirAll(filepath.Dir(w.path(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	all := append([]string{"-v", "error", "-i", wav, "-metadata", "album=" + album, "-metadata", "album_artist=" + artist,
		"-metadata", "title=" + rel, "-metadata", "RELEASETYPE=" + kind}, args...)
	if out, err := exec.Command("ffmpeg", append(all, w.path(rel))...).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

// doubled takes the prints, this many, compares and returns the groups.
func (w world) doubled(t *testing.T, printed int) library.Doubles {
	t.Helper()
	if got, err := w.library.PrintSound(context.Background()); err != nil || got != printed {
		t.Fatalf("printed %d, want %d: %v", got, printed, err)
	}
	if _, err := w.library.FindDoubles(); err != nil {
		t.Fatal(err)
	}
	found, err := w.library.Doubles(model.ListedDoubles, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// checkPair is the song on the album and on the sampler.
func checkPair(t *testing.T, found library.Doubles) {
	t.Helper()
	if found.Total != 1 || len(found.Groups[0].Tracks) != 2 || !found.Groups[0].Sampler || found.Printed != 3 || found.Files != 3 {
		t.Fatalf("%+v", found)
	}
	if got := found.Groups[0].Tracks[1]; got.Album != "Hits" || got.Codec != "mpeg" || got.Bitrate == 0 || got.Length == 0 {
		t.Errorf("%+v", got)
	}
}

// The same song in another format and with other tags is found, once per
// file; a sampler is named; a hidden group stays away.
func TestDoublesFound(t *testing.T) {
	if out, _ := exec.Command("ffmpeg", "-hide_banner", "-muxers").Output(); !strings.Contains(string(out), "chromaprint") {
		t.Skip("ffmpeg without Chromaprint")
	}
	w := newWorld(t)
	w.encoded(t, "Ann/Fog/1.flac", 1, "Fog", "Ann", "album")
	w.encoded(t, "Ann/Fog/2.flac", 2, "Fog", "Ann", "album")
	w.encoded(t, "Various Artists/Hits/7.mp3", 1, "Hits", "Various Artists", "compilation", "-b:a", "96k")
	w.scan(t, library.Result{Albums: 2, Read: 2})
	asked := []string{}
	w.library.UsePrinter(chromaprint{&asked})

	found := w.doubled(t, 3)
	checkPair(t, found)

	// Only what is new is printed again.
	w.encoded(t, "Bo/Sea/1.flac", 3, "Sea", "Bo", "album")
	w.scan(t, library.Result{Albums: 3, Read: 1})
	if found = w.doubled(t, 1); found.Total != 1 || len(asked) != 4 {
		t.Errorf("again: %+v, asked %v", found, asked)
	}

	if err := w.library.HideDoubles(found.Groups[0].Key); err != nil {
		t.Fatal(err)
	}
	if found = w.doubled(t, 0); found.Total != 0 {
		t.Errorf("hidden, but: %+v", found.Groups)
	}
	// A further copy is news.
	w.encoded(t, "Cy/Copy/1.ogg", 1, "Copy", "Cy", "album")
	w.scan(t, library.Result{Albums: 4, Read: 1})
	if found = w.doubled(t, 1); found.Total != 1 || len(found.Groups[0].Tracks) != 3 {
		t.Errorf("a third copy: %+v", found)
	}
}

type broken struct{ err error }

func (b broken) Raw(context.Context, string) ([]uint32, time.Duration, error) {
	return nil, 0, b.err
}

// Without the program nothing counts as done, so the next night tries again.
func TestDoublesNoProgram(t *testing.T) {
	w := newWorld(t)
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
	w.scan(t, library.Result{Albums: 1, Read: 1})
	if n, err := w.library.PrintSound(context.Background()); n != 0 || err != nil {
		t.Error("without a printer:", n, err)
	}

	w.library.UsePrinter(broken{fpcalc.ErrMissing})
	if _, err := w.library.PrintSound(context.Background()); !errors.Is(err, fpcalc.ErrMissing) {
		t.Error("missing:", err)
	}
	// A file that cannot be opened waits; one that cannot be decoded is done.
	for _, c := range []struct {
		printer broken
		want    int
	}{{broken{os.ErrPermission}, 0}, {broken{}, 1}} {
		w.library.UsePrinter(c.printer)
		if n, err := w.library.PrintSound(context.Background()); err != nil || n != c.want {
			t.Error(c.printer.err, n, err)
		}
	}
}

// retitled writes a new title into the second track of the album, as the
// owner does it on its page.
func (w world) retitled(t *testing.T, title string) int64 {
	t.Helper()
	want := w.untouched(t)
	want.Tracks[1]["TITLE"] = title
	if err := w.library.AskEdit(editFolder, want); err != nil {
		t.Fatal(err)
	}
	planned := w.settled(t).Planned
	if err := w.library.AskWrite(editFolder, planned); err != nil {
		t.Fatal(err)
	}
	if edit := w.settled(t); edit.Failed != nil {
		t.Fatal(edit.Failed)
	}
	return planned
}

// printed is how many files PrintSound took the print of.
func (w world) printed(t *testing.T) int {
	t.Helper()
	n, err := w.library.PrintSound(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Writing tags leaves the sound as it was: the print holds on, also after the
// undo. A file someone else changed before is printed anew.
func TestPrintsAfterTagChange(t *testing.T) {
	w := editing(t)
	w.library.UsePrinter(broken{})
	if n := w.printed(t); n != 2 {
		t.Fatal(n)
	}

	id := w.retitled(t, "Second")
	if n := w.printed(t); n != 0 {
		t.Errorf("after the edit: %d", n)
	}
	changes := change.New(repos.NewChanges(w.db), repos.NewMark(w.db), apply.New(w.folders, apply.Writable), w.folders)
	if _, err := changes.Undo(id); err != nil {
		t.Fatal(err)
	}
	if n := w.printed(t); n != 0 {
		t.Errorf("after the undo: %d", n)
	}

	// Not yet read into the catalogue: the print is not of the file as it is.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(w.path(editFolder+"/2.flac"), later, later); err != nil {
		t.Fatal(err)
	}
	w.retitled(t, "Third")
	if n := w.printed(t); n != 1 {
		t.Errorf("changed elsewhere: %d", n)
	}
}

// rewriting writes to the file while its print is taken.
type rewriting struct{ does func(file string) }

func (r rewriting) Raw(_ context.Context, file string) ([]uint32, time.Duration, error) {
	r.does(file)
	return []uint32{1}, time.Second, nil
}

// A print is only kept of a file that is still there as it was.
func TestPrintsGone(t *testing.T) {
	for name, does := range map[string]func(string){
		"gone":    func(file string) { os.Remove(file) },
		"changed": func(file string) { os.WriteFile(file, []byte("other"), 0o644) },
	} {
		w := newWorld(t)
		w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}})
		w.scan(t, library.Result{Albums: 1, Read: 1})
		w.library.UsePrinter(rewriting{does})
		if n := w.printed(t); n != 0 {
			t.Error(name, n)
		}
	}
}

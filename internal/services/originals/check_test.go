package originals

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// hooked is the real decoder, with something done after each file it has read.
type hooked struct {
	Decoder
	asked []string
	after func(file string)
	// says overrides what comes out for a file, by its name; once
	says map[string]time.Duration
}

func (h *hooked) Decode(ctx context.Context, file string) (time.Duration, error) {
	length, err := h.Decoder.Decode(ctx, file)
	h.asked = append(h.asked, filepath.Base(file))
	if said, ok := h.says[filepath.Base(file)]; ok {
		delete(h.says, filepath.Base(file))
		length = said
	}
	if h.after != nil {
		h.after(file)
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	return length, err
}

// checking is a service that can check, with its decoder.
func checking(t *testing.T) (s site, decoder *hooked, library, backup string) {
	t.Helper()
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	s, library, backup = originalsOf(t)
	decoder = &hooked{Decoder: program}
	s.UseDecoder(decoder, jobs.New())
	return s, decoder, library, backup
}

// noise writes sound of changing loudness, so that a variable bit rate varies:
// loud for the first seconds, then silent.
func noise(t *testing.T, path string, seconds, loud string, options ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	source := "aevalsrc=if(lt(t\\," + loud + ")\\,random(0)\\,0):s=22050:d=" + seconds
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", source, "-metadata", "album=Fog", "-metadata", "artist=Ann Lee"}, options...)
	if out, err := exec.Command(ffmpeg.Program, append(args, path)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
}

const (
	checkedBook = "Ann Lee/Fog/Fog.m4b"
	partOne     = "Fog/1.mp3"
	partTwo     = "Fog/2.mp3"
)

// fogParted puts a book of so many seconds into the library and two files of six
// seconds into backup, and reads both.
func fogParted(t *testing.T, s site, library, backup, seconds string, options ...string) {
	t.Helper()
	noise(t, filepath.Join(library, checkedBook), seconds, seconds, options...)
	noise(t, filepath.Join(backup, partOne), "6", "6")
	noise(t, filepath.Join(backup, partTwo), "6", "6")
	scanned(t, s, books.Result{Books: 1, Read: 1})
}

// run checks and tells of the one original "kind why check failed file".
func run(t *testing.T, s site) string {
	t.Helper()
	if err := s.checkOriginals(context.Background()); err != nil {
		t.Fatal(err)
	}
	return state(t, s)
}

func state(t *testing.T, s site) string {
	t.Helper()
	found, err := s.Originals()
	if err != nil || len(found) != 1 {
		t.Fatalf("%+v, %v", found, err)
	}
	one := found[0]
	out := strings.Join(strings.Fields(strings.Join([]string{string(one.Kind), string(one.Why), string(one.Check), string(one.Failed), one.File}, " ")), " ")
	if one.MayGo() != (one.Kind == MatchSure && one.Check == CheckGood) {
		t.Errorf("may go: %v of %s", one.MayGo(), out)
	}
	return out
}

func wantState(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// cut leaves the first part of a file.
func cut(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err == nil {
		err = os.Truncate(path, info.Size()*6/10)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// damage zeroes bytes in the middle of a file.
func damage(t *testing.T, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	clear(content[len(content)/2 : len(content)/2+len(content)/10])
	write(t, path, string(content))
}

func TestCheckOriginals(t *testing.T) {
	cases := []struct {
		name    string
		seconds string // of the m4b
		options []string
		before  func(t *testing.T, library, backup string)
		want    string
	}{
		{name: "good", seconds: "12", want: "sure good"},
		{name: "cut off", seconds: "12", want: "unsure length failed length",
			before: func(t *testing.T, _, backup string) { cut(t, filepath.Join(backup, partTwo)) }},
		{name: "damaged", seconds: "12", want: "sure failed unreadable backup/" + partTwo,
			before: func(t *testing.T, _, backup string) { damage(t, filepath.Join(backup, partTwo)) }},
		{name: "m4b damaged", seconds: "12", want: "sure failed unreadable novels/" + checkedBook,
			before: func(t *testing.T, library, _ string) { damage(t, filepath.Join(library, checkedBook)) }},
		{name: "m4b cut off", seconds: "12", options: []string{"-movflags", "+faststart"}, want: "sure failed unreadable novels/" + checkedBook,
			before: func(t *testing.T, library, _ string) { cut(t, filepath.Join(library, checkedBook)) }},
		// The head of the MP3 does not count, so only the name tells the book.
		{name: "5 s shorter", seconds: "7", want: "unsure length failed length",
			before: func(t *testing.T, _, backup string) {
				noise(t, filepath.Join(backup, partTwo), "6", "1", "-y", "-q:a", "2", "-write_xing", "0")
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _, library, backup := checking(t)
			noise(t, filepath.Join(library, checkedBook), c.seconds, c.seconds, c.options...)
			noise(t, filepath.Join(backup, partOne), "6", "6")
			noise(t, filepath.Join(backup, partTwo), "6", "6")
			if c.before != nil {
				c.before(t, library, backup)
			}
			scanned(t, s, books.Result{Books: 1, Read: 1})
			wantState(t, run(t, s), c.want)
		})
	}
}

// The length of an MP3 of variable bit rate without a head is a guess, until it
// is decoded. A checked original is not decoded again.
func TestCheckGuessedLength(t *testing.T) {
	s, decoder, library, backup := checking(t)
	noise(t, filepath.Join(library, checkedBook), "12", "12")
	noise(t, filepath.Join(backup, partOne), "12", "2", "-q:a", "2", "-write_xing", "0")
	scanned(t, s, books.Result{Books: 1, Read: 1})
	readOriginals(t, s, 1)
	wantState(t, state(t, s), "unsure estimated unchecked")

	wantState(t, run(t, s), "sure good")
	wantState(t, run(t, s), "sure good")
	if !slices.Equal(decoder.asked, []string{"1.mp3", "Fog.m4b"}) {
		t.Errorf("decoded: %q", decoder.asked)
	}
}

// A check holds until a file of either side differs, and is made anew.
func TestCheckStale(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, library, backup string)
		again  string // after the next check
	}{
		{"written", func(t *testing.T, _, backup string) { noise(t, filepath.Join(backup, partTwo), "6", "3", "-y") }, "sure good"},
		{"added", func(t *testing.T, _, backup string) { write(t, filepath.Join(backup, "Fog/desc.txt"), "Wet.") }, "sure good"},
		{"gone", func(t *testing.T, _, backup string) {
			if err := os.Remove(filepath.Join(backup, partTwo)); err != nil {
				t.Fatal(err)
			}
		}, "unsure length stale"},
		{"m4b written", func(t *testing.T, library, _ string) { noise(t, filepath.Join(library, checkedBook), "12", "3", "-y") }, "sure good"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _, library, backup := checking(t)
			fogParted(t, s, library, backup, "12")
			wantState(t, run(t, s), "sure good")

			c.change(t, library, backup)
			if _, err := s.ScanOriginals(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Scan(context.Background(), novels, atOnce); err != nil {
				t.Fatal(err)
			}
			if got := state(t, s); !strings.HasSuffix(got, " stale") {
				t.Errorf("changed: %q", got)
			}
			wantState(t, run(t, s), c.again)
		})
	}
}

// A book that left the catalogue takes its check with it.
func TestCheckBookGone(t *testing.T) {
	s, _, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	wantState(t, run(t, s), "sure good")
	if err := os.Rename(filepath.Join(library, "Ann Lee/Fog"), filepath.Join(library, "Ann Lee/Mist")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scan(context.Background(), novels, atOnce); err != nil {
		t.Fatal(err)
	}
	wantState(t, state(t, s), "sure stale")
	wantState(t, run(t, s), "sure good")
}

// What changes while it is decoded does not count.
func TestCheckWhileWritten(t *testing.T) {
	for _, name := range []string{"1.mp3", "Fog.m4b"} {
		t.Run(name, func(t *testing.T) {
			s, decoder, library, backup := checking(t)
			fogParted(t, s, library, backup, "12")
			decoder.after = func(file string) {
				if filepath.Base(file) != name {
					return
				}
				later := time.Now().Add(time.Hour)
				if err := os.Chtimes(file, later, later); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.checkOriginals(context.Background()); !errors.Is(err, errMoved) {
				t.Errorf("run: %v", err)
			}
			wantState(t, state(t, s), "sure unchecked")
		})
	}
}

// A stopped check goes on with what has none; it runs in its queue only.
func TestCheckStop(t *testing.T) {
	s, decoder, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.backup.queue.Serve(ctx)

	decoder.after = func(string) { s.StopOriginals() }
	ask := func() {
		t.Helper()
		if err := s.AskOriginals(); err != nil {
			t.Fatal(err)
		}
		for s.Checking().Running {
			time.Sleep(10 * time.Millisecond)
		}
	}
	ask()
	wantState(t, state(t, s), "sure unchecked")

	decoder.after = nil
	ask()
	wantState(t, state(t, s), "sure good")
	if got := s.Checking(); got != (books.Progress{Read: 1, Total: 1}) {
		t.Errorf("progress: %+v", got)
	}
}

// A disk that is not there ends the run, and nothing fails for it.
func TestCheckNoDisk(t *testing.T) {
	gone := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Rename(dir, dir+".away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s, _, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	readOriginals(t, s, 1)
	gone(t, backup)
	if err := s.checkOriginals(context.Background()); !errors.Is(err, errNoneLeft) {
		t.Errorf("before: %v", err)
	}

	for _, root := range []model.Root{model.RootBackup, model.RootLibrary} {
		s, decoder, library, backup := checking(t)
		fogParted(t, s, library, backup, "12")
		decoder.after = func(string) {
			decoder.after = nil
			gone(t, map[model.Root]string{model.RootBackup: backup, model.RootLibrary: library}[root])
		}
		want := map[model.Root]error{model.RootBackup: errNoneLeft, model.RootLibrary: errNoBooks}[root]
		if err := s.checkOriginals(context.Background()); !errors.Is(err, want) {
			t.Errorf("%s gone: %v", root, err)
		}
		if checks, err := s.backup.store.Checks(); err != nil || len(checks) != 0 {
			t.Errorf("%s gone: %+v, %v", root, checks, err)
		}
	}
}

// A file the disk does not give leaves its original unchecked; the others are
// checked, and the run says so at its end.
func TestCheckBadSector(t *testing.T) {
	s, _, library, backup := checking(t)
	sea := []string{"-metadata", "album=Sea"}
	noise(t, filepath.Join(library, checkedBook), "12", "12")
	noise(t, filepath.Join(library, "Ann Lee/Sea/Sea.m4b"), "8", "8", sea...)
	noise(t, filepath.Join(backup, partOne), "12", "12")
	noise(t, filepath.Join(backup, "Sea/1.mp3"), "8", "8", sea...)
	scanned(t, s, books.Result{Books: 2, Read: 2})
	damage(t, filepath.Join(backup, partOne))

	sector := errors.New("input/output error")
	s.backup.raw = func(ctx context.Context, folders files.Folders, place model.Place) error {
		if place.Rel == partOne {
			return sector
		}
		return scan.ReadThrough(ctx, folders, place)
	}
	err := s.checkOriginals(context.Background())
	if !errors.Is(err, sector) || !strings.Contains(err.Error(), partOne) || !strings.Contains(err.Error(), "1 original") {
		t.Errorf("run: %v", err)
	}

	found, err := s.Originals()
	if err != nil || len(found) != 2 || found[0].Check != CheckNone || !found[1].MayGo() {
		t.Errorf("%+v, %v", found, err)
	}
	if got := s.Checking(); got.Read != 2 || got.Total != 2 {
		t.Errorf("progress: %+v", got)
	}
}

// A disk that fails for all ends the run at once.
func TestCheckDeadDisk(t *testing.T) {
	s, _, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	damage(t, filepath.Join(backup, partOne))
	s.backup.raw = func(context.Context, files.Folders, model.Place) error {
		if err := os.RemoveAll(filepath.Join(backup, "Fog")); err != nil {
			t.Fatal(err)
		}
		return errors.New("transport endpoint is not connected")
	}
	if err := s.checkOriginals(context.Background()); !errors.Is(err, errNoneLeft) {
		t.Errorf("run: %v", err)
	}
}

func TestCheckWithoutProgram(t *testing.T) {
	s, _, _ := originalsOf(t)
	if err := s.AskOriginals(); !errors.Is(err, ErrNoDecoder) {
		t.Errorf("no program: %v", err)
	}
}

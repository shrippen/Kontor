package books

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const seaBook = "Ann Lee/Sea/Sea.m4b"

// twoChecked is a service with two books and their originals, Fog first.
func twoChecked(t *testing.T) (s *Service, decoder *hooked, library, backup string, log *repos.Changes) {
	t.Helper()
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	folders, d := testkit.Folders(t), testkit.Database(t)
	folders[model.RootBackup] = t.TempDir()
	lib := libraryOn(d, novels, folders)
	lib.Changes = change.New(repos.NewChanges(d).Of(novels), lib.Marks, apply.New(folders, apply.Writable), folders)
	s = New([]Library{lib})
	s.UseOriginals(repos.NewOriginals(d), folders)
	decoder = &hooked{Decoder: program}
	s.UseDecoder(decoder, jobs.New())
	library, backup = folders[model.RootLibrary], folders[model.RootBackup]

	sea := []string{"-metadata", "album=Sea"}
	noise(t, filepath.Join(library, checkedBook), "12", "12")
	noise(t, filepath.Join(library, seaBook), "8", "8", sea...)
	noise(t, filepath.Join(backup, partOne), "12", "12")
	noise(t, filepath.Join(backup, "Sea/1.mp3"), "8", "8", sea...)
	scanned(t, s, Result{Books: 2, Read: 2})
	return s, decoder, library, backup, repos.NewChanges(d).Of(novels)
}

// checksOf tells of each original how far it is checked.
func checksOf(t *testing.T, s *Service) string {
	t.Helper()
	found, err := s.Originals()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, one := range found {
		out = append(out, one.Name+" "+string(one.Check))
	}
	return strings.Join(out, ", ")
}

// What lies in the folder of a book beside its audio files does not stop its
// check, nor that of others.
func TestCheckBesideTheBook(t *testing.T) {
	cases := map[string]func(t *testing.T, folder string){
		"a link": func(t *testing.T, folder string) {
			if err := os.Symlink("Fog.m4b", filepath.Join(folder, "link.jpg")); err != nil {
				t.Fatal(err)
			}
		},
		"a book below": func(t *testing.T, folder string) {
			noise(t, filepath.Join(folder, "Extra/Extra.m4b"), "3", "3", "-metadata", "album=Extra")
		},
	}
	for name, beside := range cases {
		t.Run(name, func(t *testing.T) {
			s, _, library, _, _ := twoChecked(t)
			beside(t, filepath.Join(library, "Ann Lee/Fog"))
			if _, err := s.Scan(context.Background(), novels, atOnce); err != nil {
				t.Fatal(err)
			}
			err := s.checkOriginals(context.Background())
			if got := checksOf(t, s); err != nil || got != "Fog good, Sea good" {
				t.Errorf("%s, %v", got, err)
			}
		})
	}
}

func TestCheckShutBesideTheBook(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		s, _, library, _, _ := twoChecked(t)
		write(t, filepath.Join(library, "Ann Lee/Fog/.thumbs/a.jpg"), "x")
		testkit.Close(t, filepath.Join(library, "Ann Lee/Fog/.thumbs"))
		err := s.checkOriginals(context.Background())
		if got := checksOf(t, s); err != nil || got != "Fog good, Sea good" {
			t.Errorf("%s, %v", got, err)
		}
	})
}

// While a library is read or a change runs, the check waits; it passes over
// nothing.
func TestCheckWaits(t *testing.T) {
	cases := map[string]func(t *testing.T, s *Service, log *repos.Changes) (over func()){
		"a library is read": func(_ *testing.T, s *Service, _ *repos.Changes) func() {
			lib := s.shelves[novels]
			lib.progress.set(Progress{Running: true})
			return func() { lib.progress.set(Progress{}) }
		},
		"a change runs": func(t *testing.T, _ *Service, log *repos.Changes) func() {
			running := model.Change{Kind: model.ChangeMove, Folder: "Ann Lee/Fog", State: model.StateRunning, Created: time.Now()}
			id, err := log.Add(running)
			if err != nil {
				t.Fatal(err)
			}
			return func() {
				if err := log.SetState(id, model.StateFailed, ""); err != nil {
					t.Error(err)
				}
			}
		},
	}
	for name, busy := range cases {
		t.Run(name, func(t *testing.T) {
			s, decoder, _, _, log := twoChecked(t)
			ended := make(chan struct{})
			decoder.after = func(string) {
				decoder.after = nil
				over := busy(t, s, log)
				time.AfterFunc(2*fixPause, func() {
					defer close(ended)
					over()
				})
			}
			err := s.checkOriginals(context.Background())
			defer func() { <-ended }()
			if got := checksOf(t, s); err != nil || got != "Fog good, Sea good" {
				t.Errorf("%s, %v", got, err)
			}
		})
	}
}

// A reason that stays ends the check with it, and the rest is not counted.
func TestCheckUnsettled(t *testing.T) {
	s, decoder, _, _, _ := twoChecked(t)
	decoder.after = func(file string) {
		if filepath.Base(file) == "Fog.m4b" {
			s.shelves[novels].partial.Store(true)
		}
	}
	err := s.checkOriginals(context.Background())
	if !errors.Is(err, errUnsettled) || !strings.Contains(err.Error(), novels) {
		t.Errorf("run: %v", err)
	}
	if got := s.Checking(); got.Read != 1 || got.Total != 2 {
		t.Errorf("progress: %+v", got)
	}
	if err := s.checkOriginals(context.Background()); !errors.Is(err, errUnsettled) || len(decoder.asked) != 2 {
		t.Errorf("again: %v, %q", err, decoder.asked)
	}
}

// An original that changed since the run began is counted and named at its end.
func TestCheckChangedMeanwhile(t *testing.T) {
	s, decoder, _, backup, _ := twoChecked(t)
	decoder.after = func(string) {
		decoder.after = nil
		write(t, filepath.Join(backup, "Sea/desc.txt"), "Wet.")
	}
	err := s.checkOriginals(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Sea") || !strings.Contains(err.Error(), "1 original") {
		t.Errorf("run: %v", err)
	}
	if got := s.Checking(); got.Read != 2 || got.Total != 2 {
		t.Errorf("progress: %+v", got)
	}
}

// "Unreadable" may have been the disk: the next run looks again. A length that
// differs stays until a file changes.
func TestCheckAgain(t *testing.T) {
	for name, want := range map[string]string{"1.mp3": "sure good", "Fog.m4b": "sure good"} {
		t.Run(name, func(t *testing.T) {
			s, decoder, library, backup := checking(t)
			fogParted(t, s, library, backup, "12")
			decoder.says = map[string]time.Duration{name: 0}
			if got := run(t, s); !strings.HasPrefix(got, "sure failed unreadable") {
				t.Fatalf("first: %q", got)
			}
			wantState(t, run(t, s), want)
		})
	}

	s, decoder, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	decoder.says = map[string]time.Duration{"Fog.m4b": 7 * time.Second}
	wantState(t, run(t, s), "sure failed length")
	asked := len(decoder.asked)
	wantState(t, run(t, s), "sure failed length")
	if len(decoder.asked) != asked {
		t.Errorf("decoded again: %q", decoder.asked)
	}
}

// No right to read a file is no damage of it.
func TestCheckNoRight(t *testing.T) {
	s, _, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	damage(t, filepath.Join(library, checkedBook))
	scanned(t, s, Result{Books: 1, Read: 1})
	s.backup.raw = func(context.Context, files.Folders, model.Place) error { return fs.ErrPermission }

	err := s.checkOriginals(context.Background())
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("run: %v", err)
	}
	wantState(t, state(t, s), "sure unchecked")
}

// Names that are no UTF-8 are kept byte for byte.
func TestCheckOddNames(t *testing.T) {
	s, decoder, library, backup := checking(t)
	noise(t, filepath.Join(library, checkedBook), "12", "12")
	noise(t, filepath.Join(backup, partOne), "12", "12")
	write(t, filepath.Join(backup, "Fog/K\xf6nig.jpg"), "x")
	scanned(t, s, Result{Books: 1, Read: 1})

	wantState(t, run(t, s), "sure good")
	wantState(t, run(t, s), "sure good")
	if len(decoder.asked) != 2 {
		t.Errorf("decoded: %q", decoder.asked)
	}
}

// A book changed on the disk that no scan has seen is not decoded.
func TestCheckBookNotAsCatalogued(t *testing.T) {
	s, decoder, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	noise(t, filepath.Join(library, checkedBook), "12", "3", "-y")

	if err := s.checkOriginals(context.Background()); !errors.Is(err, errMoved) {
		t.Errorf("run: %v", err)
	}
	if slices.Contains(decoder.asked, "Fog.m4b") {
		t.Errorf("decoded: %q", decoder.asked)
	}
	wantState(t, state(t, s), "sure unchecked")
}

// The length of the m4b is that of its samples, and so are those of the
// sources, also where their heads are not known to guess.
func TestCheckCountsSamples(t *testing.T) {
	s, decoder, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	decoder.says = map[string]time.Duration{"1.mp3": 3 * time.Second}
	wantState(t, run(t, s), "unsure length failed length")
}

// Two books of one name: the measured length tells which one is compared.
func TestCheckAfterMeasuring(t *testing.T) {
	s, _, library, backup := checking(t)
	noise(t, filepath.Join(library, checkedBook), "12", "12")
	noise(t, filepath.Join(library, "Ann Lee/Fog long/Fog.m4b"), "30", "30")
	noise(t, filepath.Join(backup, partOne), "12", "2", "-q:a", "2", "-write_xing", "0")
	scanned(t, s, Result{Books: 2, Read: 2})
	wantState(t, run(t, s), "unsure namesakes good")
}

// Only an m4b is compared with.
func TestCheckNoM4B(t *testing.T) {
	s, decoder, library, backup := checking(t)
	noise(t, filepath.Join(library, "Ann Lee/Fog/Fog.mp3"), "12", "12")
	noise(t, filepath.Join(backup, partOne), "12", "2", "-q:a", "2", "-write_xing", "0")
	scanned(t, s, Result{Books: 1, Read: 1})

	wantState(t, run(t, s), "unsure nom4b unchecked")
	if !slices.Equal(decoder.asked, []string{"1.mp3"}) {
		t.Errorf("decoded: %q", decoder.asked)
	}
}

// Asked twice, it runs once.
func TestCheckAskedTwice(t *testing.T) {
	s, _, library, backup := checking(t)
	fogParted(t, s, library, backup, "12")
	for range 2 {
		if err := s.AskOriginals(); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.backup.queue.Serve(ctx)
	for s.Checking().Running {
		time.Sleep(10 * time.Millisecond)
	}
	if got := s.Checking(); got != (Progress{Read: 1, Total: 1}) {
		t.Errorf("progress: %+v", got)
	}
}

func TestMayGo(t *testing.T) {
	for _, kind := range []MatchKind{MatchSure, MatchUnsure, MatchNone} {
		for _, check := range []CheckState{CheckNone, CheckGood, CheckFailed, CheckStale} {
			want := kind == MatchSure && check == CheckGood
			if got := (Match{Kind: kind, Check: check}).MayGo(); got != want {
				t.Errorf("%s %s: %v", kind, check, got)
			}
		}
	}
}

// A check of one book says nothing once the match means another.
func TestCheckOfAnotherBook(t *testing.T) {
	then := model.File{Name: "Fog.m4b", Size: 1, Changed: time.Unix(1, 0)}
	found := compared{
		books: []shelved{{library: novels, card: model.BookEntry{Folder: "a"}, sound: []model.File{then}}},
		checks: map[string]model.OriginalCheck{"Fog": {Name: "Fog", Library: novels, Folder: "a", Verdict: model.CheckPassed,
			M4B: []model.Measured{{File: then}}}},
	}
	for folder, want := range map[string]CheckState{"a": CheckGood, "b": CheckStale} {
		m := Match{Books: []BookAt{{Library: novels, Folder: folder}}}
		found.checkOf(&m, model.Original{Name: "Fog"})
		if m.Check != want {
			t.Errorf("%s: %s", folder, m.Check)
		}
	}
}

func TestCheckStopWhileWaiting(t *testing.T) {
	s, _, _, _, _ := twoChecked(t)
	s.shelves[novels].progress.set(Progress{Running: true})
	ctx, stop := context.WithTimeout(context.Background(), 2*fixPause)
	defer stop()
	if err := s.checkOriginals(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("run: %v", err)
	}
}

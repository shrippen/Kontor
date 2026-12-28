package originals

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

// sureOne is a service with one book and its original, both read: sure.
func sureOne(t *testing.T) (s site, library, backup string, db *sql.DB) {
	t.Helper()
	folders, d := testkit.Folders(t), testkit.Database(t)
	db = d
	folders[model.RootBackup] = t.TempDir()
	lib := libraryOn(d, novels, folders)
	lib.Changes = change.New(repos.NewChanges(d).Of(novels), lib.Marks, apply.New(folders, apply.Writable), folders)
	s = siteOf(lib)
	s.UseOriginals(repos.NewOriginals(d), folders)
	library, backup = folders[model.RootLibrary], folders[model.RootBackup]

	tags := model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann Lee"}}
	testkit.Audio(t, filepath.Join(library, "Ann Lee/Fog/Fog.m4b"), tags)
	testkit.Audio(t, filepath.Join(backup, "Fog/1.mp3"), tags)
	scanned(t, s, books.Result{Books: 1, Read: 1})
	if got := readOriginals(t, s, 1); !slices.Equal(got, []string{"Fog sure  Ann Lee/Fog"}) {
		t.Fatalf("not sure to begin with: %q", got)
	}
	return s, library, backup, db
}

func wantWhy(t *testing.T, s site, what string, want MatchWhy) {
	t.Helper()
	found, err := s.Originals()
	if err != nil || len(found) == 0 || found[0].Why != want {
		t.Errorf("%s: %+v, %v, want %q", what, found, err, want)
	}
}

// waiting reads no chapters until it is let go.
type waiting struct{ asked, go_ chan struct{} }

func (w waiting) Chapters(context.Context, string) ([]model.Chapter, error) {
	w.asked <- struct{}{}
	<-w.go_
	return nil, nil
}

// While a library is read, its catalogue still has the old of a changed book.
func TestOriginalsWhileLibraryIsRead(t *testing.T) {
	s, library, _, _ := sureOne(t)
	reader := waiting{make(chan struct{}), make(chan struct{})}
	s.UseChapters(reader)
	write(t, filepath.Join(library, "Ann Lee/Fog/desc.txt"), "Wet.")
	done := make(chan error)
	go func() {
		_, err := s.Scan(context.Background(), novels, atOnce)
		done <- err
	}()
	<-reader.asked

	wantWhy(t, s, "while it is read", WhyLibraries)
	close(reader.go_)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	wantWhy(t, s, "read", "")
}

// A library that is not all read, or in which a change runs, leaves nothing sure.
func TestOriginalsLibraryUnknown(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, s site, db *sql.DB){
		"not read since the start": func(t *testing.T, s site, _ *sql.DB) { failRead(t, s, "gone") },
		"changed since":            func(t *testing.T, _ site, db *sql.DB) { changed(t, repos.NewChanges(db).Of(novels)) },
		"a folder that is shut": func(t *testing.T, s site, _ *sql.DB) {
			if err := s.Library(novels).Books.SetShut(model.Shut{"Bo"}); err != nil {
				t.Fatal(err)
			}
		},
		"a change that runs": func(t *testing.T, s site, db *sql.DB) {
			lib := s.Library(novels)
			running := model.Change{Kind: model.ChangeMove, Folder: "Ann Lee/Fog", State: model.StateRunning, Created: time.Now()}
			if _, err := repos.NewChanges(db).Of(lib.Name).Add(running); err != nil {
				t.Fatal(err)
			}
		},
	} {
		s, _, _, db := sureOne(t)
		spoil(t, s, db)
		wantWhy(t, s, name, WhyLibraries)
	}
}

// Backup counts as read only after a reading that ended without a failure and
// left nothing out, since the start and not while the next runs.
func TestOriginalsBackupUnknown(t *testing.T) {
	s, _, backup, _ := sureOne(t)

	restarted := siteOf(*s.Library(novels))
	restarted.UseOriginals(s.backup.store, s.backup.folders)
	scanned(t, restarted, books.Result{Books: 1})
	wantWhy(t, restarted, "not read since the start", WhyBackup)

	s.backup.begun.Add(1)
	wantWhy(t, s, "while it is read", WhyBackup)

	readOriginals(t, s, 0)
	wantWhy(t, s, "read again", "")

	write(t, filepath.Join(backup, "notes.txt"), "x")
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ScanOriginals(stopped); err == nil {
		t.Fatal("not stopped")
	}
	wantWhy(t, s, "stopped", WhyBackup)

	readOriginals(t, s, 1)
	for _, problem := range []model.OriginalProblem{model.OriginalUnread, model.OriginalShut} {
		if err := s.backup.store.Put(model.Original{Name: "other", Problem: problem}); err != nil {
			t.Fatal(err)
		}
		wantWhy(t, s, "another is "+string(problem), WhyBackup)
	}
}

// A file that keeps size and time was still written to, as by a program that
// tags and sets the time back.
func TestScanTimeSetBack(t *testing.T) {
	s, _, backup, _ := sureOne(t)
	path := filepath.Join(backup, "Fog/1.mp3")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond) // the clock of the file system is coarse
	write(t, path, string(data))
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	readOriginals(t, s, 1)
	readOriginals(t, s, 0)
}

// Files are kept in the order they are heard: 2 before 10.
func TestScanOriginalOrder(t *testing.T) {
	s, _, backup := originalsOf(t)
	for _, name := range []string{"10.mp3", "2.mp3", "1.mp3"} {
		testkit.Audio(t, filepath.Join(backup, "x", name), nil)
	}
	readOriginals(t, s, 1)
	stored, err := s.backup.store.All()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, file := range stored[0].Files {
		got = append(got, file.Name)
	}
	if want := []string{"1.mp3", "2.mp3", "10.mp3"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// Nothing is sure once a scan, of backup or a library, ran while the database
// was read: what was asked before it and after it then differs.
func TestOriginalsReadMeanwhile(t *testing.T) {
	whole := readState{libraries: "libraries 1", run: 1, scanned: true}
	with := func(change func(*readState)) readState {
		out := whole
		change(&out)
		return out
	}
	for name, c := range map[string]struct {
		after readState
		want  coverage
	}{
		"nothing ran":          {whole, allRead},
		"a library was read":   {with(func(s *readState) { s.libraries = "libraries 2" }), someRead},
		"backup is being read": {with(func(s *readState) { s.scanned, s.run = false, 2 }), partRead},
		"backup was read":      {with(func(s *readState) { s.run = 2 }), partRead},
		"the run failed":       {with(func(s *readState) { s.scanned = false }), partRead},
	} {
		if got := coverageOf(whole, c.after, nil); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Of an original in which a file went, what was known stays.
func TestScanFileGoes(t *testing.T) {
	s, _, backup, _ := sureOne(t)
	stored, err := s.backup.store.All()
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.backup.take(stored[0], model.Original{Name: "Fog", Problem: model.OriginalUnread})
	if err != nil || got.Problem != model.OriginalUnread || !reflect.DeepEqual(got.Files, stored[0].Files) {
		t.Errorf("kept: %+v, %v", got, err)
	}

	// Gone between the listing and the opening.
	if err := os.Remove(filepath.Join(backup, "Fog/1.mp3")); err != nil {
		t.Fatal(err)
	}
	got, err = s.backup.read(stored[0])
	if err != nil || got.Problem != model.OriginalUnread {
		t.Errorf("opened: %+v, %v", got, err)
	}
}

// What LAME writes, with a cover and a playlist beside, is sure.
func TestScanOrdinaryOriginals(t *testing.T) {
	s, library, backup := originalsOf(t)
	tags := model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann Lee"}}
	m4bPath := filepath.Join(library, "Ann Lee/Fog/Fog.m4b")
	tone(t, m4bPath, 12, "-metadata", "album=Fog", "-metadata", "artist=Ann Lee")
	for name, options := range map[string][]string{"1.mp3": {"-b:a", "128k"}, "2.mp3": {"-q:a", "4"}, "3.mp3": {"-b:a", "32k"}} {
		path := filepath.Join(backup, "Fog", name)
		tone(t, path, 4, append(options, "-metadata", "album="+tags["ALBUM"][0], "-metadata", "artist="+tags["ARTIST"][0])...)
		testkit.Pictures(t, path, 1)
	}
	write(t, filepath.Join(backup, "Fog/Fog.m3u"), "1.mp3\n2.mp3\n3.mp3\n")
	write(t, filepath.Join(backup, "Fog/folder.jpg"), string(testkit.Cover(t)))
	scanned(t, s, books.Result{Books: 1, Read: 1})

	if got := readOriginals(t, s, 1); !slices.Equal(got, []string{"Fog sure  Ann Lee/Fog"}) {
		t.Errorf("%q", got)
	}
}

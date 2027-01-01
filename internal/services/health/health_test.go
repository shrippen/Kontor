package health

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

const gb = 1000 * 1000 * 1000

// world is a service on folders of its own, with disks and a clock of its own.
type world struct {
	*Service
	t     *testing.T
	store *repos.Health
	now   time.Time
	dirs  map[PlaceKind]string

	mu     sync.Mutex
	disks  map[string]files.Room
	asked  map[string]int
	hung   map[string]chan struct{}
	backup time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	w := &world{t: t, store: repos.NewHealth(testkit.Database(t)), now: time.Date(2026, 12, 27, 12, 0, 0, 0, time.Local),
		dirs: map[PlaceKind]string{}, disks: map[string]files.Room{}, asked: map[string]int{}, hung: map[string]chan struct{}{}}
	var places []Place
	for i, kind := range []PlaceKind{KindLibrary, KindInbox, KindTrash, KindConfig} {
		dir := filepath.Join(root, string(kind))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		w.dirs[kind] = dir
		// Library and inbox share a disk.
		w.disks[dir] = files.Room{Disk: uint64(max(i, 1)), Free: 100 * gb}
		places = append(places, Place{Kind: kind, Path: dir})
	}

	w.Service = New(Parts{Store: w.store, Places: places, Libraries: []string{"Novels"},
		Outside: []model.OutsideService{model.ServiceMusicBrainz}, From: Sources{
			Shut: func(library string) (model.Shut, error) { return model.Shut{}, nil },
			Damaged: func() (map[string][]model.Damaged, error) {
				return map[string][]model.Damaged{"a": {{File: "1"}, {File: "2"}}}, nil
			},
			NotOver: func() (model.NotOver, error) { return model.NotOver{}, nil },
			Failed: func() (map[string]model.NotOver, error) {
				return map[string]model.NotOver{"": {Count: 1, Oldest: 9}, "Novels": {Count: 2, Oldest: 4}}, nil
			},
			Backup: func() (time.Time, error) { return w.backup, nil },
			Trash:  w.trashSize,
		}})
	w.backup = w.now.Add(-time.Hour)
	w.Service.now = func() time.Time { return w.now }
	w.room, w.wait = w.disk, 100*time.Millisecond
	return w
}

// trashSize adds up the files at the top of the trash.
func (w *world) trashSize(context.Context, string) (size int64, shut int, err error) {
	entries, err := os.ReadDir(w.dirs[KindTrash])
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return 0, 0, err
		}
		size += info.Size()
	}
	return size, 0, err
}

func (w *world) disk(dir string) (files.Room, error) {
	w.mu.Lock()
	w.asked[dir]++
	hung, room := w.hung[dir], w.disks[dir]
	w.mu.Unlock()
	if hung != nil {
		<-hung
	}
	return room, nil
}

func (w *world) measure() Report {
	w.t.Helper()
	if err := w.Measure(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	w.sizing.Wait()
	return w.report()
}

func (w *world) report() Report {
	w.t.Helper()
	out, err := w.Report()
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// Folders of one disk are one, with the free space of each day; little room
// and an old backup are warned about.
func TestMeasure(t *testing.T) {
	w := newWorld(t)
	if got := w.report(); got.Measured || got.Warnings() != 0 {
		t.Fatalf("before the first: %+v", got)
	}

	got := w.measure()
	if len(got.Disks) != 3 || len(got.Disks[0].Places) != 2 || got.Warnings() != 0 {
		t.Fatalf("disks: %+v", got.Disks)
	}
	if got.Libraries[0].Damaged != 2 || got.Libraries[1].Name != "Novels" || got.Failed != (model.NotOver{Count: 3, Oldest: 4}) {
		t.Errorf("collection: %+v %+v", got.Libraries, got.Failed)
	}

	w.disks[w.dirs[KindLibrary]] = files.Room{Disk: 1, Free: 49 * gb}
	w.now = w.now.AddDate(0, 0, 3)
	got = w.measure()
	if !got.Disks[0].Low || !got.BackupOld || got.Warnings() != 2 || len(got.Disks[0].History) != 2 {
		t.Errorf("three days on: %+v, old %v", got.Disks[0], got.BackupOld)
	}

	// A year of history is kept.
	w.now = w.now.AddDate(1, 0, 1)
	if got = w.measure(); len(got.Disks[0].History) != 1 {
		t.Errorf("after a year: %+v", got.Disks[0].History)
	}
}

// No backup at all and a database in memory are warned about.
func TestNoBackup(t *testing.T) {
	w := newWorld(t)
	w.backup = time.Time{}
	w.disks[w.dirs[KindConfig]] = files.Room{Disk: 3, Free: 100 * gb, Memory: true}
	if got := w.measure(); !got.BackupOld || !got.InMemory || !got.Backup.IsZero() || got.Warnings() != 2 {
		t.Errorf("no backup, in memory: %+v", got)
	}
}

// A disk that does not answer holds up neither the others nor the next
// measuring, and is asked once until it answers.
func TestHungDisk(t *testing.T) {
	w := newWorld(t)
	stuck := make(chan struct{})
	w.hung[w.dirs[KindLibrary]] = stuck
	defer close(stuck)

	for range 3 {
		start := time.Now()
		got := w.measure()
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("waited %v", took)
		}
		if len(got.Unchecked) != 1 || got.Unchecked[0].State != model.PlaceSilent || len(got.Disks) != 3 || got.Warnings() != 1 {
			t.Errorf("unchecked %+v, disks %+v", got.Unchecked, got.Disks)
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if n := w.asked[w.dirs[KindLibrary]]; n != 1 {
		t.Errorf("the hung disk was asked %d times", n)
	}
}

// A folder that is not there is missing; a trash not made yet is not.
func TestMissing(t *testing.T) {
	w := newWorld(t)
	for _, kind := range []PlaceKind{KindInbox, KindTrash} {
		if err := os.Remove(w.dirs[kind]); err != nil {
			t.Fatal(err)
		}
	}
	got := w.measure()
	if len(got.Unchecked) != 1 || got.Unchecked[0].Place.Kind != KindInbox || got.Unchecked[0].State != model.PlaceMissing {
		t.Errorf("unchecked %+v", got.Unchecked)
	}
	if size, counted := got.Trashes[0].Size(); !counted || size != 0 {
		t.Errorf("trash %d %v", size, counted)
	}
}

// The trash is counted once a day.
func TestTrashSize(t *testing.T) {
	w := newWorld(t)
	put := func(name string) {
		if err := os.WriteFile(filepath.Join(w.dirs[KindTrash], name), []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	size := func() int64 {
		bytes, _ := w.measure().Trashes[0].Size()
		return bytes
	}

	put("a")
	if got := size(); got != 5 {
		t.Fatalf("size %d", got)
	}
	put("b")
	if got := size(); got != 5 {
		t.Errorf("counted again on the same day: %d", got)
	}
	w.now = w.now.AddDate(0, 0, 1)
	if got := size(); got != 10 {
		t.Errorf("the next day: %d", got)
	}
}

// Scans, failed jobs and what was heard of services are reported; a like
// answer within a minute is not written again.
func TestKept(t *testing.T) {
	w := newWorld(t)
	w.Scanned(model.HealthScan{Library: "Novels", Items: 3}, errors.New("gone"))
	w.JobFailed()
	w.JobFailed()

	w.Heard(model.ServiceMusicBrainz, model.OutsideAnswered, 0)
	first := w.now
	w.now = w.now.Add(time.Second)
	w.Heard(model.ServiceMusicBrainz, model.OutsideAnswered, 0)
	w.Heard(model.ServiceMusicBrainz, model.OutsideStatus, 503)

	got := w.report()
	heard := got.Outside[0]
	if !heard.OK.Equal(first) || !heard.Failed.Equal(w.now) || heard.Status != 503 {
		t.Errorf("heard %+v", heard)
	}
	if got.FailedJobs != 2 || got.FailedScans() != 1 || got.Libraries[1].Scan.Items != 3 || got.Warnings() != 1 {
		t.Errorf("jobs %d, libraries %+v", got.FailedJobs, got.Libraries)
	}

	w.now = w.now.AddDate(0, 0, 1)
	if got := w.report(); got.FailedJobs != 0 {
		t.Errorf("yesterday's jobs: %d", got.FailedJobs)
	}
}

// The copy in a second folder has an age of its own. It stays known while its
// disk is away, and grows old.
func TestSecondCopy(t *testing.T) {
	w := newWorld(t)
	if r := w.measure(); r.Mirrored || r.CopyOld {
		t.Errorf("without a second folder: %+v", r)
	}

	made := w.now
	w.parts.From.Copy = func() (time.Time, error) { return made, nil }
	if r := w.measure(); !r.Mirrored || r.CopyOld || r.Copy.Unix() != made.Unix() {
		t.Errorf("fresh: %+v", r)
	}

	w.parts.From.Copy = func() (time.Time, error) { return time.Time{}, nil }
	w.now = w.now.Add(stale)
	if r := w.measure(); !r.CopyOld || r.Copy.Unix() != made.Unix() {
		t.Errorf("away: %+v", r)
	}
}

// The disk of the second copy may hang: the others are measured, and it is told.
func TestHungCopy(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	stuck := make(chan struct{})
	defer close(stuck)
	w.parts.Places = append(w.parts.Places, Place{Kind: KindCopy, Path: dir})
	w.hung[dir] = stuck
	w.parts.From.Copy = func() (time.Time, error) { <-stuck; return time.Time{}, nil }

	for range 2 {
		start := time.Now()
		got := w.measure()
		if time.Since(start) > 5*time.Second || len(got.Disks) != 3 {
			t.Fatalf("waited %v: %+v", time.Since(start), got.Disks)
		}
		if len(got.Unchecked) != 1 || got.Unchecked[0].Place.Kind != KindCopy || got.Unchecked[0].State != model.PlaceSilent {
			t.Errorf("unchecked %+v", got.Unchecked)
		}
	}
}

// An empty mount point is no library, and its missing trash is not empty.
func TestAway(t *testing.T) {
	w := newWorld(t)
	for i := range w.parts.Places {
		if kind := w.parts.Places[i].Kind; kind == KindLibrary || kind == KindTrash {
			w.parts.Places[i].Away = func() bool { return true }
		}
	}
	if err := os.Remove(w.dirs[KindTrash]); err != nil {
		t.Fatal(err)
	}
	got := w.measure()
	if len(got.Unchecked) != 2 || got.Unchecked[0].State != model.PlaceMissing || got.Warnings() != 2 {
		t.Errorf("%+v", got.Unchecked)
	}
	if _, counted := got.Trashes[0].Size(); counted {
		t.Error("the trash counts as empty")
	}
}

// A small disk that holds but the copies of the database is no worry.
func TestSmallCopyDisk(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	w.parts.Places = append(w.parts.Places, Place{Kind: KindCopy, Path: dir})
	w.disks[dir] = files.Room{Disk: 9, Free: 30 * gb}
	if got := w.measure(); got.LowDisks() != 0 {
		t.Errorf("%+v", got.Disks)
	}
	w.disks[dir] = files.Room{Disk: 1, Free: 30 * gb} // that of the library too
	w.disks[w.dirs[KindLibrary]] = w.disks[dir]
	if got := w.measure(); got.LowDisks() != 1 {
		t.Errorf("%+v", got.Disks)
	}
}

// What a driver reads in a refusal replaces the status heard just before, also
// when the next run brings both again.
func TestHeardPro(t *testing.T) {
	w := newWorld(t)
	for range 2 {
		w.Heard(model.ServiceMusicBrainz, model.OutsideStatus, 403)
		w.Heard(model.ServiceMusicBrainz, model.OutsidePro, 403)
		got := w.report().Outside
		if !slices.ContainsFunc(got, func(o model.Outside) bool { return o.Name == model.ServiceMusicBrainz && o.Problem == model.OutsidePro }) {
			t.Fatalf("heard %+v", got)
		}
		w.now = w.now.Add(2 * again)
	}
}

// A refused key, read in the answer, says more than the status heard before.
func TestHeardKey(t *testing.T) {
	w := newWorld(t)
	w.Heard(model.ServiceMusicBrainz, model.OutsideStatus, 403)
	w.Heard(model.ServiceMusicBrainz, model.OutsideKey, 403)
	got := w.report().Outside
	if !slices.ContainsFunc(got, func(o model.Outside) bool { return o.Name == model.ServiceMusicBrainz && o.Problem == model.OutsideKey }) {
		t.Errorf("heard %+v", got)
	}
}

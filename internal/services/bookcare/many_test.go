package bookcare

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/originals"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

const dramas = "Dramas"

// shelves names books.Service, so that site can embed both services.
type shelves = books.Service

// site is the originals with the books they are matched with.
type site struct {
	*shelves
	*originals.Service
}

// useInbox hands the books an inbox and has the moves come back.
func (s site) useInbox(in books.Inbox) {
	s.UseInbox(in)
	s.Resume()
}

// manySite is two libraries with a book each, both originals checked: Fog of
// Novels, Sea of Dramas. They share inbox, trash and backup.
type manySite struct {
	s               site
	care            *Care
	backup, trash   string
	libraries       map[string]string // folder by name
	changes         map[string]*change.Service
	logs            map[string]*repos.Changes
	serve, shutDown func()
	fixes           *jobs.Queue // that of the runs
	hooks           *hooks
}

func many(t *testing.T) manySite {
	t.Helper()
	program, err := ffmpeg.New(ffmpeg.Program)
	if err != nil {
		t.Skipf("no ffmpeg here: %v", err)
	}
	d, shared := testkit.Database(t), testkit.Folders(t)
	shared[model.RootBackup] = t.TempDir()
	w := manySite{backup: shared[model.RootBackup], trash: shared[model.RootTrash], libraries: map[string]string{}, changes: map[string]*change.Service{}, logs: map[string]*repos.Changes{}, hooks: &hooks{}}
	music := testkit.Folders(t)
	all := change.Libraries{model.MusicLibrary: change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(music, apply.Writable), music)}
	var libs []books.Library
	for _, name := range []string{novels, dramas} {
		folders := maps.Clone(shared)
		if name == dramas {
			folders[model.RootLibrary] = t.TempDir()
		}
		lib := libraryOn(d, name, folders)
		lib.Changes = change.New(repos.NewChanges(d).Of(name), lib.Marks, hooked{apply.New(folders, apply.Writable), w.hooks}, folders)
		rules, err := paths.NewBooks(settings.Paths{Rules: []settings.PathRule{{Path: "$author/$title/$title"}}})
		if err != nil {
			t.Fatal(err)
		}
		lib.Paths = rules
		libs = append(libs, lib)
		w.libraries[name], w.changes[name], w.logs[name], all[name] = folders[model.RootLibrary], lib.Changes, repos.NewChanges(d).Of(name), lib.Changes
		if err := all.Adopt(name); err != nil {
			t.Fatal(err)
		}
	}
	held := books.New(libs)
	w.s = site{held, originals.New(held)}
	w.s.UseOriginals(repos.NewOriginals(d), shared)
	checks := jobs.New()
	w.s.UseDecoder(program, checks)
	queue := jobs.New()
	w.fixes = queue
	w.s.useInbox(books.Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
	w.care = New(w.s.shelves, w.s.Service)

	sea := []string{"-metadata", "album=Sea"}
	noise(t, filepath.Join(w.libraries[novels], checkedBook), "12", "12")
	noise(t, filepath.Join(w.libraries[dramas], seaBook), "8", "8", sea...)
	noise(t, filepath.Join(w.backup, partOne), "12", "12")
	noise(t, filepath.Join(w.backup, "Sea/1.mp3"), "8", "8", sea...)
	w.read(t)
	serving(t, checks)
	w.check(t)

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	started := false
	w.serve = func() {
		started = true
		go func() { queue.Serve(ctx); close(done) }()
		for !queue.Serving() {
			time.Sleep(time.Millisecond)
		}
	}
	w.shutDown = func() {
		stop()
		if started {
			<-done
		}
	}
	t.Cleanup(w.shutDown)
	return w
}

func (w manySite) read(t *testing.T) {
	t.Helper()
	for _, name := range w.s.Names() {
		if _, err := w.s.Scan(context.Background(), name, atOnce); err != nil {
			t.Fatal(err)
		}
	}
}

// check checks the originals, as the page asks for it.
func (w manySite) check(t *testing.T) {
	t.Helper()
	if err := w.s.AskOriginals(); err != nil {
		t.Fatal(err)
	}
	for w.s.Checking().Running {
		time.Sleep(10 * time.Millisecond)
	}
	if said := w.s.Checking().Err; said != "" {
		t.Fatal(said)
	}
}

// picks are the ready originals as the page shows them.
func (w manySite) picks(t *testing.T, names ...string) (out []originals.OriginalPick) {
	t.Helper()
	found, err := w.s.Review()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		for _, one := range found.Ready {
			if one.Name == name {
				out = append(out, originals.OriginalPick{Name: name, Book: one.Books[0], Seen: one.Seen})
			}
		}
	}
	if len(out) != len(names) {
		t.Fatalf("not ready: %v of %v", names, review(t, w.s.Service))
	}
	return out
}

// ended waits for the run and tells how it ended.
func (w manySite) ended(t *testing.T) string {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); w.care.Retiring().Running; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run does not end")
		}
	}
	now := w.care.Retiring()
	out := fmt.Sprintf("%d of %d", now.Done, now.Total)
	for _, one := range now.Skipped {
		out += ", " + one.Folder + " " + string(one.Why)
	}
	if now.Err != "" {
		out += ", ended"
	}
	return out
}

func (w manySite) run(t *testing.T, picks []originals.OriginalPick) string {
	t.Helper()
	if err := w.care.AskRetireAll(picks); err != nil {
		t.Fatal(err)
	}
	return w.ended(t)
}

func (w manySite) back(t *testing.T) string {
	t.Helper()
	if err := w.care.AskRetireBack(w.care.Retiring().Run); err != nil {
		t.Fatal(err)
	}
	return w.ended(t)
}

// files is what backup holds below itself, without the mark.
func (w manySite) files(t *testing.T) map[string]string {
	t.Helper()
	out := testkit.Tree(t, w.backup)
	delete(out, filepath.Join(w.backup, model.OwnPrefix+"backup"))
	delete(out, w.backup)
	return out
}

func (w manySite) there(name string) bool {
	_, err := os.Stat(filepath.Join(w.backup, name))
	return err == nil
}

// during has act called under the lock of the writer, before the first step of
// each original of a run, the n-th from 1: the guard of the changes asks there
// first whether backup lies apart.
func (w manySite) during(act func(n int) error) {
	n := 0
	w.s.AskApart(func() error {
		if !w.hooks.held {
			return nil // asked before the change too
		}
		n++
		return act(n)
	})
}

// hooks are what a test hangs into the writers of the libraries.
type hooks struct {
	held   bool   // the lock of a writer
	locked func() // each time it is taken
}

// hooked is a writer that tells hooks of its lock.
type hooked struct {
	change.Writer
	hooks *hooks
}

func (h hooked) Lock() (func(), error) {
	if h.hooks.locked != nil {
		h.hooks.locked()
	}
	unlock, err := h.Writer.Lock()
	if err != nil {
		return nil, err
	}
	h.hooks.held = true
	return func() { h.hooks.held = false; unlock() }, nil
}

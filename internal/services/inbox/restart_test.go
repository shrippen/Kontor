package inbox

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const (
	keptQueue   = "changes"
	restartWait = time.Minute
)

// rewired is the service as a start of the program wires it: its queue keeps
// in the database of the world. Nothing is served yet.
func (w *waitWorld) rewired() *Service {
	queue := jobs.New()
	queue.Keep(keptQueue, repos.NewJobs(w.db))
	return newService(w.folders, w.mbClient, nil, w.changes, w.matches, repos.NewAlbums(w.db), w.rules, queue)
}

func (w *waitWorld) rows(t *testing.T) []model.StoredJob {
	t.Helper()
	rows, err := repos.NewJobs(w.db).List(keptQueue)
	must(t, err)
	return rows
}

// restarted has the program start, do what is kept and end.
func (w *waitWorld) restarted(t *testing.T) *Service {
	t.Helper()
	s := w.rewired()
	must(t, s.queue.Restore())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(restartWait); len(s.queue.List()) > 0 || !s.queue.Serving(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
	for _, one := range w.rows(t) {
		t.Errorf("a job is left: %s %s", one.Kind, one.Key)
	}
	return s
}

// Each ask is given, the program ends before it runs; the next one does it.
// Then the same again, as if it had ended after the work and before the row
// was gone: nothing more happens, and nothing fails.
func TestAsksOutliveRestart(t *testing.T) {
	cases := []struct {
		name string
		ask  func(t *testing.T, s *Service)
		done func(t *testing.T, w *waitWorld)
	}{
		{"preview", askedPreview, func(t *testing.T, w *waitWorld) { previewed(t, w, "preview/Fog") }},
		{"search", func(t *testing.T, s *Service) { must(t, s.askSearch("preview/Fog")) }, func(t *testing.T, w *waitWorld) {
			if w.searches < 2 {
				t.Errorf("%d searches", w.searches)
			}
		}},
		{"move", func(t *testing.T, s *Service) {
			_, _, err := s.AskMoves([]string{"preview/Fog"}, "prepare")
			must(t, err)
		}, movedTo("prepare/Fog/01.flac")},
		{"trash", func(t *testing.T, s *Service) {
			_, _, err := s.AskTrash([]string{"preview/Fog"})
			must(t, err)
		}, movedTo("")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := fogWorld(t, "preview/Fog", true)
			s := w.rewired()
			served(t, s)
			c.ask(t, s)
			w.twice(t, c.done)
		})
	}
}

// twice restarts on what is kept, checks it, and restarts once more with the
// same rows.
func (w *waitWorld) twice(t *testing.T, done func(t *testing.T, w *waitWorld)) {
	t.Helper()
	kept := w.rows(t)
	if len(kept) != 1 {
		t.Fatalf("kept %v", kept)
	}
	w.restarted(t)
	done(t, w)
	changes, files := w.changed(t), w.everything(t)

	journal := repos.NewJobs(w.db)
	_, err := journal.Add(keptQueue, kept[0].Kind, kept[0].Key, kept[0].Data)
	must(t, err)
	s := w.restarted(t)
	if err := s.queue.Err(jobs.Kind(kept[0].Kind), kept[0].Key); err != nil {
		t.Error("repeated:", err)
	}
	got := w.changed(t)
	if kept[0].Kind == string(askPreview) {
		got = changes // a repeated preview replaces the one before
	}
	if got != changes || !maps.Equal(files, w.everything(t)) {
		t.Errorf("repeated, it did more: %d changes, then %d", changes, got)
	}
}

func (w *waitWorld) changed(t *testing.T) int {
	t.Helper()
	list, err := w.changes.List(100)
	must(t, err)
	return len(list)
}

// everything are the files of the inbox and the library.
func (w *waitWorld) everything(t *testing.T) map[string]string {
	t.Helper()
	out := testkit.Tree(t, w.folders[model.RootInbox])
	for name, sum := range testkit.Tree(t, w.folders[model.RootLibrary]) {
		out["library/"+name] = sum
	}
	return out
}

func askedPreview(t *testing.T, s *Service) {
	t.Helper()
	must(t, s.AskPreview("preview/Fog", foggy, 0, ""))
}

func previewed(t *testing.T, w *waitWorld, folder string) {
	t.Helper()
	planned, err := w.changes.Planned(folder)
	if err != nil || planned.ID == 0 {
		t.Errorf("no preview: %v", err)
	}
}

// movedTo checks that the folder left preview, and lies at to if one is named.
func movedTo(to string) func(t *testing.T, w *waitWorld) {
	return func(t *testing.T, w *waitWorld) {
		t.Helper()
		files := testkit.Tree(t, w.folders[model.RootInbox])
		at := func(rel string) string { return filepath.Join(w.folders[model.RootInbox], rel) }
		if _, ok := files[at("preview/Fog/01.flac")]; ok {
			t.Error("still there")
		}
		if _, ok := files[at(to)]; to != "" && !ok {
			t.Errorf("not at %s: %v", to, files)
		}
	}
}

// A store and a store of all are done once; the albums of an order wait again.
func TestStoresOutliveRestart(t *testing.T) {
	for name, give := range map[string]func(t *testing.T, s *Service, id int64){
		"store": func(t *testing.T, s *Service, id int64) { must(t, s.AskStore("preview/Fog", id)) },
		"all": func(t *testing.T, s *Service, id int64) {
			taken, _, err := s.AskCleanStores([]Plan{{Folder: "preview/Fog", ID: id}})
			if err != nil || taken != 1 {
				t.Fatalf("%d taken, %v", taken, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := fogWorld(t, "preview/Fog", true)
			must(t, w.takeAsked(context.Background(), ask{kind: askPreview, folder: "preview/Fog", wish: wish{previewWish: previewWish{Release: foggy}}}))
			planned, err := w.changes.Planned("preview/Fog")
			must(t, err)
			s := w.rewired()
			served(t, s)
			give(t, s, planned.ID)

			again := w.rewired()
			must(t, again.queue.Restore())
			if !again.work("preview/Fog").queued {
				t.Error("the album does not wait")
			}
			w.twice(t, func(t *testing.T, w *waitWorld) {
				done, err := w.changes.Get(planned.ID)
				if err != nil || done.State != model.StateApplied {
					t.Errorf("%s %v", done.State, err)
				}
			})
			if left := w.Service.LeftOut(); len(left) != 0 {
				t.Errorf("left out: %v", left)
			}
		})
	}
}

// An order repeated after its album was stored, the search still there, leaves
// nothing out.
func TestStoreAllRepeated(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	must(t, w.takeAsked(context.Background(), ask{kind: askPreview, folder: "preview/Fog", wish: wish{previewWish: previewWish{Release: foggy}}}))
	planned, err := w.changes.Planned("preview/Fog")
	must(t, err)
	must(t, w.changes.Apply(planned.ID))

	must(t, w.storeClean(context.Background(), Plan{Folder: "preview/Fog", ID: planned.ID}))
	if left := w.LeftOut(); len(left) != 0 {
		t.Errorf("left out: %v", left)
	}
}

// A split is done once.
func TestSplitOutlivesRestart(t *testing.T) {
	w := newMix(t)
	queue := jobs.New()
	queue.Keep(keptQueue, repos.NewJobs(w.db))
	s := newService(w.folders, nil, nil, w.Service.changes, w.matches, w.albums, w.rules, queue)
	served(t, s)
	found, err := w.matches.All()
	must(t, err)
	must(t, s.AskSplit(mix, w.seen(found[mix])))

	world := &waitWorld{Service: w.Service, folders: w.folders, matches: w.matches, db: w.db}
	world.twice(t, func(t *testing.T, world *waitWorld) {
		files := testkit.Tree(t, world.folders[model.RootInbox])
		for _, name := range []string{"preview/Mix - Fog/01.flac", "preview/Mix - Sea/CD2/01.flac"} {
			if _, ok := files[filepath.Join(world.folders[model.RootInbox], name)]; !ok {
				t.Errorf("no %s: %v", name, files)
			}
		}
	})
}

// The owner clicks, the program ends, and another album takes the name: what
// was clicked is not done to it, whether the search saw it first or not.
func TestAsksOfAnotherAlbum(t *testing.T) {
	cases := map[string]func(t *testing.T, s *Service){
		"trash": func(t *testing.T, s *Service) {
			_, _, err := s.AskTrash([]string{"preview/Fog"})
			must(t, err)
		},
		"move": func(t *testing.T, s *Service) {
			_, _, err := s.AskMoves([]string{"preview/Fog"}, "prepare")
			must(t, err)
		},
		"preview": askedPreview,
	}
	for name, give := range cases {
		for _, first := range []string{"search", "job"} {
			t.Run(name+"/"+first+" first", func(t *testing.T) {
				w := fogWorld(t, "preview/Fog", true)
				s := w.rewired()
				served(t, s)
				give(t, s)

				w.replaced(t, "preview/Fog")
				if first == "search" {
					must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
				}
				before := w.everything(t)
				s = w.restarted(t)
				if !maps.Equal(before, w.everything(t)) || w.changed(t) != 0 {
					t.Errorf("done to the new album: %v", w.everything(t))
				}
				// Without a search the row is the old one; the reason shows
				// all the same.
				if row, _ := (&waitWorld{Service: s}).shown(t, "preview/Fog"); !row.Dropped {
					t.Error("no reason shown")
				}
			})
		}
	}
}

// replaced puts another album under the name of the folder.
func (w *waitWorld) replaced(t *testing.T, folder string) {
	t.Helper()
	dir := filepath.Join(w.folders[model.RootInbox], folder)
	must(t, os.RemoveAll(dir))
	testkit.Audio(t, filepath.Join(dir, "01.flac"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bo"}, "ALBUMARTIST": {"Bo"}, "TITLE": {"Wave"}, "TRACKNUMBER": {"1"}})
}

// A voiding of previews comes back too: else a preview of the old choice that
// a kept job plans after the restart could be stored.
func TestVoidOutlivesRestart(t *testing.T) {
	w := fogWorld(t, "preview/Fog", true)
	s := w.rewired()
	served(t, s)
	askedPreview(t, s)
	must(t, s.reassigned("preview/Fog"))

	s = w.restarted(t)
	planned, err := w.changes.Planned("preview/Fog")
	must(t, err)
	if void, err := s.voided("preview/Fog", planned.ID); err != nil || !void || planned.ID == 0 {
		t.Errorf("preview %d not void: %v", planned.ID, err)
	}
}

// A split of a folder whose files were replaced since, with the same names and
// albums, is not carried out.
func TestSplitOfOtherFiles(t *testing.T) {
	w := newMix(t)
	queue := jobs.New()
	queue.Keep(keptQueue, repos.NewJobs(w.db))
	s := newService(w.folders, nil, nil, w.Service.changes, w.matches, w.albums, w.rules, queue)
	served(t, s)
	found, err := w.matches.All()
	must(t, err)
	must(t, s.AskSplit(mix, w.seen(found[mix])))

	w.audio(t, "01.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"Another, longer title"}})
	w.search(t)
	before := testkit.Tree(t, w.folders[model.RootInbox])
	world := &waitWorld{Service: w.Service, folders: w.folders, matches: w.matches, db: w.db}
	world.restarted(t)
	if !maps.Equal(before, testkit.Tree(t, w.folders[model.RootInbox])) {
		t.Errorf("the other files were split: %v", testkit.Tree(t, w.folders[model.RootInbox]))
	}
}

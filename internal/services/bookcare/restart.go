package bookcare

import (
	"context"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/services/originals"
)

// The runs of Care outlive a restart as the requests of the inbox do (books):
// every job looks again before it writes, and what a run has done is told by
// the history.

// keptRun is what is kept of a run: the books to put right, or the changes to
// take back. Folder names are bytes: they need not be UTF-8.
type keptRun struct {
	Kind  model.HintKind `json:"kind,omitempty"`
	Run   int64          `json:"run"`
	Picks []keptPick     `json:"picks,omitempty"`
	Back  []keptBack     `json:"back,omitempty"`
}

type keptPick struct {
	Folder []byte `json:"folder"`
	Seen   string `json:"seen,omitempty"`
}

type keptBack struct {
	ID      int64  `json:"id"`
	Folder  []byte `json:"folder"`
	Library string `json:"library,omitempty"`
}

// keptOriginals is what is kept of a run over originals.
type keptOriginals struct {
	Run   int64          `json:"run"`
	Picks []keptOriginal `json:"picks,omitempty"`
	Back  []keptBack     `json:"back,omitempty"`
}

type keptOriginal struct {
	Name    []byte `json:"name"`
	Library string `json:"library"`
	Folder  []byte `json:"folder"`
	Seen    string `json:"seen"`
}

// awaitScan returns once a scan of the library has ended: until then every
// book would be left out as coming.
func (s *Care) awaitScan(ctx context.Context, lib *tended) error {
	defer s.books.Await()()
	for !lib.scanned.Load() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(books.FixPause):
		}
	}
	return nil
}

// resume tells the queue how the runs of the libraries come back.
func (s *Care) resume() {
	fixes, _ := s.books.Queues()
	jobs.ResumeData(fixes, askFix, s.fixWork)
	jobs.ResumeData(fixes, askRetireAll, s.retireAllWork)
	jobs.ResumeData(fixes, askEdit, s.editWork)
	jobs.ResumeData(fixes, askWrite, s.writeWork)
}

// keptOf is what a restart needs of a run that is about to start: the books
// picked, those left out at once too, or the changes it takes back.
func keptOf(now Fixing, tasks []task) keptRun {
	out := keptRun{Kind: now.Kind, Run: now.Run}
	for _, one := range tasks {
		if now.Back {
			out.Back = append(out.Back, keptBack{ID: one.change, Folder: []byte(one.pick.Folder)})
			continue
		}
		out.Picks = append(out.Picks, keptPick{Folder: []byte(one.pick.Folder), Seen: one.pick.Seen})
	}
	for _, one := range now.Skipped {
		out.Picks = append(out.Picks, keptPick{Folder: []byte(one.Folder), Seen: one.Seen})
	}
	return out
}

// repairOf is the way to put books right of a finding.
func (s *Care) repairOf(kind model.HintKind) repair {
	if kind == model.BookHintFolder {
		return s.folders()
	}
	return s.texts()
}

// fixTask puts one picked book right, once the library is read.
func (s *Care) fixTask(lib *tended, how repair, run int64, pick Pick) task {
	return task{pick: pick, do: func(ctx context.Context) error {
		if err := s.awaitWhole(ctx, lib); err != nil {
			return err
		}
		return how.do(ctx, lib, run, pick)
	}}
}

// fixWork is a run that came back, of the library the key names.
func (s *Care) fixWork(library string, kept keptRun) func(context.Context) error {
	lib, err := s.shelf(library)
	if err != nil {
		return func(context.Context) error { return err }
	}
	now := Fixing{Kind: kept.Kind, Run: kept.Run, Total: len(kept.Picks)}
	var tasks []task
	if kept.Back != nil {
		stand := make([]model.Change, len(kept.Back))
		for i, one := range kept.Back {
			stand[i] = model.Change{ID: one.ID, Folder: string(one.Folder)}
		}
		now.Back, now.Total, tasks = true, len(stand), lib.backTasks(stand)
	} else {
		tasks = s.fixTasks(lib, kept)
	}
	lib.fixing.next(now)
	run := s.fixRun(lib, tasks)
	return func(ctx context.Context) error {
		if err := s.awaitScan(ctx, lib); err != nil {
			return err
		}
		return run(ctx)
	}
}

// fixTasks are the tasks of a run that came back.
func (s *Care) fixTasks(lib *tended, kept keptRun) (tasks []task) {
	how := s.repairOf(kept.Kind)
	for _, one := range kept.Picks {
		pick := Pick{Folder: string(one.Folder), Seen: one.Seen}
		put := s.fixTask(lib, how, kept.Run, pick)
		tasks = append(tasks, lib.unlessPut(kept.Run, put))
	}
	return tasks
}

// unlessPut does nothing for a book that has a change of the run: it is done,
// taken back or not.
func (l *tended) unlessPut(run int64, put task) task {
	out, folder := put, put.pick.Folder
	// A move came from the folder it replaces.
	ofBook := func(c model.Change) bool { return c.Folder == folder || c.Replaces == folder }
	out.do = func(ctx context.Context) error {
		made, err := l.Changes.DoneOfRun(run)
		if err != nil || slices.ContainsFunc(made, ofBook) {
			return err
		}
		return put.do(ctx)
	}
	return out
}

// retireAllWork is a run over originals that came back.
func (s *Care) retireAllWork(_ string, kept keptOriginals) func(context.Context) error {
	if !s.backup.HasOriginals() {
		return func(context.Context) error { return books.ErrNoBackup }
	}
	defer s.books.HoldTurn()()
	s.given, s.givenOriginals = max(s.given, kept.Run), max(s.givenOriginals, kept.Run)

	now := Fixing{Run: kept.Run, Total: len(kept.Picks)}
	tasks := s.retireTasks(kept, &now)
	if kept.Back != nil {
		tasks = s.bringTasks(kept)
		now.Back, now.Total = true, len(tasks)
	}
	s.originals.next(now)
	run := s.retiringRun(tasks)
	return func(ctx context.Context) error {
		if err := s.backup.ReadAgain(ctx); err != nil {
			s.originals.fail(err)
			return err
		}
		return run(ctx)
	}
}

// retireTasks move the originals of a run that came back; those of a library
// that is gone are told in now.
func (s *Care) retireTasks(kept keptOriginals, now *Fixing) (tasks []task) {
	for _, one := range kept.Picks {
		pick := originals.OriginalPick{Name: string(one.Name), Book: originals.BookAt{Library: one.Library, Folder: string(one.Folder)}, Seen: one.Seen}
		lib := s.tended[one.Library]
		if lib == nil {
			now.skip(Pick{Folder: pick.Name}, FixSkip{Why: FixWhy(originals.RefusedGone)})
			continue
		}
		tasks = append(tasks, task{lib: lib, pick: Pick{Folder: pick.Name}, do: s.retireOnce(pick, kept.Run)})
	}
	return tasks
}

// retireOnce moves an original unless that is done.
func (s *Care) retireOnce(pick originals.OriginalPick, run int64) func(context.Context) error {
	return func(ctx context.Context) error {
		retired, err := s.backup.Retired()
		if err != nil || slices.Contains(retired, pick.Name) {
			return err
		}
		return s.retireShown(ctx, pick, run)
	}
}

// bringTasks bring back the originals of a run.
func (s *Care) bringTasks(kept keptOriginals) (tasks []task) {
	for _, one := range kept.Back {
		lib := s.tended[one.Library]
		if lib == nil {
			continue
		}
		do := func(context.Context) error { return lib.bringBack(one.ID) }
		tasks = append(tasks, task{lib: lib, pick: Pick{Folder: string(one.Folder)}, change: one.ID, do: do})
	}
	return tasks
}

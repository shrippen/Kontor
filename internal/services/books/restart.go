package books

import (
	"context"
	"errors"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// What the owner asked for outlives a restart. Every job looks again before it
// writes, as it does when asked; what a run has done is told by the history.
// An m4b that was half joined was never given its name, so it is joined anew.

// A restart finds the libraries and backup unread. A run that came back waits
// for the reading, and the scans do not wait for it meanwhile (AwaitFix).

// keptStore is what is kept of an import: the preview and what was said yes to.
type keptStore struct {
	ID    int64  `json:"id"`
	Shown string `json:"shown,omitempty"`
}

// keptLane is what is kept of a move to the other lane: where to, and the files
// the book had at the click.
type keptLane struct {
	To   []byte `json:"to"`
	Seen string `json:"seen"`
}

// keptRetire is what is kept of the move of one original: the book it became
// and what stood for it at the click (Match.Seen).
type keptRetire struct {
	Book BookAt `json:"book"`
	Seen string `json:"seen"`
}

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

// resumeInbox tells the queues how the requests of the inbox come back.
func (s *Service) resumeInbox() {
	jobs.ResumeData(s.in.Queue, askPreview, s.previewWork)
	jobs.ResumeData(s.in.Queue, askStore, s.storeWork)
	jobs.ResumeData(s.in.Queue, askLane, s.laneWork)
	jobs.ResumeData(s.in.Fixes, askRetire, s.retireAgain)
}

func (s *Service) previewWork(folder string, _ struct{}) func(context.Context) error {
	return func(ctx context.Context) error { return s.preview(ctx, folder, model.OriginOwner) }
}

// laneWork moves the book, if the folder still holds the one that was clicked.
func (s *Service) laneWork(folder string, kept keptLane) func(context.Context) error {
	return func(ctx context.Context) error {
		book, err := s.in.Waiting.Get(folder)
		if errors.Is(err, ErrNoBook) {
			return nil
		}
		if err != nil {
			return err
		}
		if shown(filesOf(book)) != kept.Seen {
			return errChanged
		}
		return s.toLane(ctx, folder, string(kept.To))
	}
}

// storeWork takes in the book by its preview, if that is still the one the
// owner saw. A book that left the list is in.
func (s *Service) storeWork(folder string, kept keptStore) func(context.Context) error {
	return func(context.Context) error {
		found, err := s.Arrival(folder)
		if errors.Is(err, ErrNoBook) {
			return nil
		}
		if err != nil {
			return err
		}
		if found.Change == nil {
			return ErrNoPreview
		}
		if found.Change.ID != kept.ID {
			return ErrNoPlan
		}
		if !heard(found.WaitingBook) {
			return ErrNotNow // the pass reads it again
		}
		if found.Mix != nil && found.Mix.Seen() != kept.Shown {
			return ErrMixed
		}
		return s.takeSaid(found, kept.ID, kept.Shown)
	}
}

// retireKept moves one original, asked now.
func (s *Service) retireKept(name string, kept keptRetire) func(context.Context) error {
	return s.retireWork(name, kept.Book)
}

// retireAgain is the move of one original that came back: another original of
// the name is left, as nobody clicked it.
func (s *Service) retireAgain(name string, kept keptRetire) func(context.Context) error {
	return func(ctx context.Context) error {
		if s.backup == nil {
			return ErrNoBackup
		}
		if err := s.readAgain(ctx); err != nil {
			return err
		}
		matches, err := s.matched()
		if err != nil {
			return err
		}
		if slices.ContainsFunc(matches, func(m Match) bool { return m.Name == name && m.Seen != kept.Seen }) {
			s.backup.refused.Store(refusalOf(name, errDiffers))
			return errDiffers
		}
		return s.retireKept(name, kept)(ctx)
	}
}

// readAgain has backup read and waits until all libraries are.
func (s *Service) readAgain(ctx context.Context) error {
	s.awaiting.Store(true)
	defer s.awaiting.Store(false)
	if _, err := s.ScanOriginals(ctx); err != nil {
		return err
	}
	_, err := s.awaitRead(ctx)
	return err
}

// awaitScan returns once a scan of the library has ended: until then every
// book would be left out as coming.
func (s *Care) awaitScan(ctx context.Context, lib *tended) error {
	s.books.awaiting.Store(true)
	defer s.books.awaiting.Store(false)
	for !lib.scanned.Load() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(fixPause):
		}
	}
	return nil
}

// resume tells the queue how the runs of the libraries come back.
func (s *Care) resume() {
	fixes, _ := s.books.queues()
	jobs.ResumeData(fixes, askFix, s.fixWork)
	jobs.ResumeData(fixes, askRetireAll, s.retireAllWork)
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
	if s.books.backup == nil {
		return func(context.Context) error { return ErrNoBackup }
	}
	s.books.turn.Lock()
	defer s.books.turn.Unlock()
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
		if err := s.books.readAgain(ctx); err != nil {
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
		pick := OriginalPick{Name: string(one.Name), Book: BookAt{Library: one.Library, Folder: string(one.Folder)}, Seen: one.Seen}
		lib := s.tended[one.Library]
		if lib == nil {
			now.skip(Pick{Folder: pick.Name}, FixSkip{Why: FixWhy(refusedGone)})
			continue
		}
		tasks = append(tasks, task{lib: lib, pick: Pick{Folder: pick.Name}, do: s.retireOnce(pick, kept.Run)})
	}
	return tasks
}

// retireOnce moves an original unless that is done.
func (s *Care) retireOnce(pick OriginalPick, run int64) func(context.Context) error {
	return func(ctx context.Context) error {
		retired, err := s.books.backup.store.Retired()
		if err != nil || slices.Contains(retired, pick.Name) {
			return err
		}
		return s.books.retireShown(ctx, pick, run)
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

package albumcare

import (
	"context"
	"errors"
	"io/fs"
	"slices"

	"kontor/internal/checks"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
)

// SkipWhy is why an album was left as it is; the texts are many.why.<why>.
type SkipWhy string

const (
	skipChanged SkipWhy = "changed" // not what the preview showed any more
	skipTrash   SkipWhy = "trash"   // the old file is no longer in the trash
	skipFailed  SkipWhy = "failed"  // see Err
	skipDisc    SkipWhy = "disc"    // another disc of the album cannot be taken back
	// a field was protected since the preview
	skipProtected SkipWhy = "protected"
)

// Skip is an album a run or a preview left out.
type Skip struct {
	Folder string
	Why    SkipWhy
	Other  string // the folder or file in the way, of a move
	Err    error  // for skipFailed and skipFiles
}

// ErrNoneBack means no change of the run stands any more.
var ErrNoneBack = model.Unavailable("nothing of this run is left to take back")

// task is what a run does to one album.
type task struct {
	folder string
	do     func() error
	// begun says whether an earlier task did this one too: do then only tells
	// how that went. nil: none does.
	begun func() bool
}

// Task is what another service does to one album in a run of many, e.g. the
// lyrics (Y-06). Do writes at most changes that carry the number of the run, so
// that the run is taken back as one.
type Task struct {
	Folder string
	Do     func(run int64) error
	// Data, instead of Do, is what UseTasks makes it from, also after a
	// restart.
	Data []byte
}

// AskTasks queues a run of tasks whose preview another page showed. It takes
// the place of a preview that waits here.
func (s *Service) AskTasks(why Purpose, tasks []Task) error {
	if !s.CanRun() {
		return library.ErrReadOnly
	}
	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.queue.Busy(askRun, "") {
		return ErrBusy
	}
	run, err := m.log.NextRun()
	if err != nil {
		return err
	}

	m.queue.Stop(askPlan, "")
	m.plans++
	if slices.ContainsFunc(tasks, func(one Task) bool { return one.Data == nil }) {
		return s.startRun(Many{Purpose: why, Run: run}, tasksFor(tasks, run), nil)
	}
	kept := keptRun{Purpose: why, Run: run}
	for _, one := range tasks {
		kept.Tasks = append(kept.Tasks, keptTask{Folder: []byte(one.Folder), Data: one.Data})
	}
	return s.startKept(kept)
}

// tasksFor are tasks as the run does them.
func tasksFor(tasks []Task, run int64) []task {
	out := make([]task, 0, len(tasks))
	for _, one := range tasks {
		out = append(out, task{folder: one.Folder, do: func() error { return one.Do(run) }})
	}
	return out
}

// AskRun queues writing the preview the page showed.
func (s *Service) AskRun(id int64) error { return s.askShown(id, everyAlbum) }

// AskSample queues writing the first albums of that preview.
func (s *Service) AskSample(id int64) error { return s.askShown(id, sampleOnly) }

func (s *Service) askShown(id int64, how share) error {
	if !s.CanRun() {
		return library.ErrReadOnly
	}
	m := s.many
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.now.Stage != StagePlanned || m.now.ID != id || len(m.now.Albums)+len(m.now.Moves) == 0 {
		return library.ErrNoEdit
	}
	if how == sampleOnly && !m.now.CanSample {
		return library.ErrNoEdit
	}
	whole, named := m.previewed()
	var rest *remainder
	if how == sampleOnly {
		whole, rest, _ = whole.trial(named) // it can: CanSample
		rest.ID = id
	}
	run, err := m.log.NextRun()
	if err != nil {
		return err
	}
	if rest != nil {
		rest.run = run
	}
	return s.startWrite(whole, run, rest)
}

// startAlbums queues writing albums of a preview of tags; the caller holds m.mu.
func (s *Service) startAlbums(p toWrite, run int64) error {
	var movable []string // one folder for each album: a move takes all its discs
	moves := map[string]bool{}
	kept := keptRun{Purpose: p.purpose, Run: run, Unchanged: p.unchanged, Tried: p.tried}
	for _, one := range p.albums {
		if one.Dir != "" && !moves[one.root] {
			moves[one.root] = true
			movable = append(movable, one.Folder)
			kept.Movable = append(kept.Movable, []byte(one.Folder))
		}
		kept.Albums = append(kept.Albums, albumKept(one))
	}
	kept.Moved = len(checks.Together(movable))
	return s.startKept(kept)
}

// CanBack says whether a run can be taken back now.
func (s *Service) CanBack() bool { return s.CanRun() && !s.many.queue.Busy(askRun, "") }

// Stands returns the changes of a run that can be taken back, newest first.
func (s *Service) Stands(run int64) ([]model.Change, error) {
	if run == 0 || !s.CanBack() {
		return nil, nil
	}
	return s.many.log.OfRun(run)
}

// Standing returns a change for each album of a run of which something can be
// taken back.
func (s *Service) Standing(run int64) ([]model.Change, error) {
	stand, err := s.Stands(run)
	return ofEachAlbum(stand), err
}

// HalfBack returns the run whose taking back was broken off and a change for
// each album of which something still stands, none while one runs. It is forgotten with a restart, as the
// history shows what stands then.
func (s *Service) HalfBack() (run int64, stand []model.Change, err error) {
	if !s.CanBack() {
		return 0, nil, nil
	}
	s.many.mu.Lock()
	run = s.many.broken
	s.many.mu.Unlock()
	stand, err = s.Stands(run)
	return run, ofEachAlbum(stand), err
}

// goesAlone says whether a change of a run is of an album as a whole: a move
// goes folder by folder, a removal takes all discs.
func goesAlone(kind model.ChangeKind) bool {
	return kind == model.ChangeMove || kind == model.ChangeRemove
}

// ofEachAlbum keeps the newest change of each album, whatever its discs, under
// the folder of the album. Moves stay apart: they go folder by folder.
//
//	Ann/Fog/CD2, Ann/Fog/CD1 ─► Ann/Fog
func ofEachAlbum(changes []model.Change) []model.Change {
	var folders []string
	for _, made := range changes {
		if !goesAlone(made.Kind) {
			folders = append(folders, made.Folder)
		}
	}
	albums := map[string]string{} // folder → that of its album
	for _, album := range checks.Together(folders) {
		for _, folder := range album.Folders {
			albums[folder] = folderOfAll(album.Folders)
		}
	}

	var out []model.Change
	told := map[string]bool{}
	for _, made := range changes {
		if goesAlone(made.Kind) {
			out = append(out, made)
			continue
		}
		made.Folder = albums[made.Folder]
		if !told[made.Folder] {
			told[made.Folder] = true
			out = append(out, made)
		}
	}
	return out
}

// folderOfAll is the folder above discs that share one, else the first of them.
func folderOfAll(folders []string) string {
	up := albumDir(folders[0])
	if slices.ContainsFunc(folders, func(folder string) bool { return folder == up || albumDir(folder) != up }) {
		return folders[0]
	}
	if len(folders) == 1 {
		return folders[0] // the one disc that stands
	}
	return up
}

// Newer returns the change that had better go back before these, or 0.
func (s *Service) Newer(changes []model.Change) (int64, error) { return s.many.log.Newer(changes) }

// NoBack says why a run has nothing to take back.
func (s *Service) NoBack() error {
	switch {
	case !s.CanRun():
		return library.ErrReadOnly
	case !s.CanBack():
		return ErrBusy
	}
	return ErrNoneBack
}

// AskBack queues taking back what still stands of a run.
func (s *Service) AskBack(run int64) error {
	stand, err := s.Stands(run)
	if err != nil {
		return err
	}
	if len(stand) == 0 {
		return s.NoBack()
	}

	s.many.mu.Lock()
	defer s.many.mu.Unlock()
	kept := keptRun{Purpose: ForBack, Run: run, Apart: !slices.ContainsFunc(stand, func(c model.Change) bool { return !goesAlone(c.Kind) })}
	for _, made := range stand {
		kept.Back = append(kept.Back, keptBack{ID: made.ID, Folder: []byte(made.Folder)})
	}
	if err := s.startKept(kept); err != nil {
		return err
	}
	s.many.apart = kept.Apart
	// A move that is taken back is not gone on with.
	return s.many.log.DropMoves(run)
}

// startRun queues a run, kept over a restart as data unless that is nil; the
// caller holds m.mu.
func (s *Service) startRun(now Many, tasks []task, data []byte) error {
	m := s.many
	if m.queue.Busy(askRun, "") {
		return ErrBusy
	}
	now.Stage, now.Total = StageRunning, len(tasks)
	before, left, apart := m.now, m.left, m.apart
	m.started(now, tasks) // before the job may count
	if err := m.queue.Add(jobs.Job{Kind: askRun, Data: data, Run: s.runRun(tasks)}); err != nil {
		m.now, m.left, m.apart = before, left, apart
		return err
	}
	return nil
}

// started begins the count of a run; the caller holds m.mu.
func (m *many) started(now Many, tasks []task) {
	m.now = now
	m.apart = now.Purpose == ForMove || now.Purpose == ForTwice
	m.left = map[string]int{}
	for _, one := range tasks {
		m.left[one.folder]++
	}
}

// runRun is the job of a run. Cut short by the end of the program it says so,
// and is kept.
func (s *Service) runRun(tasks []task) func(context.Context) error {
	return func(ctx context.Context) error {
		s.runAll(ctx, tasks)
		return ctx.Err()
	}
}

// StopRun ends the run after the album it is at.
func (s *Service) StopRun() {
	if s.many != nil {
		s.many.queue.Stop(askRun, "")
	}
}

// runAll does one album after the other (change.RunAll).
func (s *Service) runAll(ctx context.Context, tasks []task) {
	m := s.many
	defer m.end()
	defer s.lib.RunBegins()() // ends before the run is told as done
	pieces, counted := make([]change.Piece, 0, len(tasks)), 0
	for _, one := range tasks {
		pieces = append(pieces, change.Piece{
			Library: s.edits.changes,
			Do:      func(context.Context) error { return one.do() },
			Count:   func(err error) { counted++; m.count(one.folder, err) },
		})
	}
	ended := change.RunAll(ctx, pieces)
	if ended != nil {
		m.fail(ended)
	}

	// Another disc of the album wrote these before the run ended.
	for _, one := range tasks[counted:] {
		if one.begun == nil || !one.begun() {
			continue
		}
		if err := one.do(); isWritten(err) || ended == nil {
			m.count(one.folder, err)
		}
	}
}

func (m *many) end() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now.Stage = StageDone
	// Stopped, or nothing could be written.
	m.now.Stopped = m.now.Done+len(m.now.Skipped) < m.now.Total
	m.settle()
	if m.now.Purpose != ForBack {
		return
	}

	// Broken off: not all were tried.
	switch {
	case m.now.Stopped:
		m.broken = m.now.Run
	case m.broken == m.now.Run:
		m.broken = 0
	}
}

func (m *many) fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now.Err = err.Error()
}

// isWritten says whether a task did its album: written but not read since is
// written all the same.
func isWritten(err error) bool { return err == nil || errors.Is(err, library.ErrUnread) }

func (m *many) count(folder string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if isWritten(err) {
		m.now.Done++
		m.left[folder]--
		return
	}

	skip := skipOf(folder, err)
	m.now.Skipped = append(m.now.Skipped, skip)
}

// skipOf says why an album was left out.
func skipOf(folder string, err error) Skip {
	if left, ok := errors.AsType[*leftOut](err); ok {
		return left.skip(folder)
	}

	skip := Skip{Folder: folder, Why: skipFailed, Err: err}
	switch {
	case errors.Is(err, library.ErrKept):
		skip.Why, skip.Err = skipProtected, nil
	case errors.Is(err, change.ErrNoOriginal):
		skip.Why, skip.Err = skipTrash, nil
	case errors.Is(err, change.ErrTaken), errors.Is(err, change.ErrOccupied):
		skip.Why, skip.Err = skipTaken, nil
	case errors.Is(err, change.ErrOneFolder):
		skip.Why, skip.Err = skipOneFolder, nil
	case errors.Is(err, library.ErrStale), errors.Is(err, change.ErrChanged), errors.Is(err, fs.ErrNotExist), errors.Is(err, library.ErrSame):
		skip.Why, skip.Err = skipChanged, nil
	}
	return skip
}

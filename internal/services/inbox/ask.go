package inbox

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

var (
	// ErrNoFolder means no search of the folder is stored.
	ErrNoFolder = model.BadInput("no such folder in auto, preview, prepare or bootleg")
	// ErrNoRelease means no release was given, or one that cannot be read.
	ErrNoRelease = model.BadInput("a release is needed")
	// ErrBootleg means a release, source or search was asked for a folder in
	// bootleg.
	ErrBootleg = model.BadInput("a bootleg takes no release, source or search")
	// ErrNoPlan means the change is not the folder's newest preview, the
	// folder changed since, or it was stored before.
	ErrNoPlan = model.Unavailable("not the latest preview of this folder, or stored already")
	// ErrReadOnly means nothing is stored now: the read-only switch is on.
	ErrReadOnly = model.Unavailable("storing is off")
	// ErrFull means too many requests wait.
	ErrFull = model.Unavailable("too many albums wait to be stored")
)

// What the owner asks for, as the jobs are named.
const (
	askPreview jobs.Kind = "inbox.preview" // plan the import and keep the plan
	askStore   jobs.Kind = "inbox.store"   // carry out a plan the owner saw
	askMove    jobs.Kind = "inbox.move"    // move the folder to another lane
	askTrash   jobs.Kind = "inbox.trash"   // put the folder in the trash
	askSplit   jobs.Kind = "inbox.split"   // give each album of the folder its own
	askSearch  jobs.Kind = "inbox.search"  // search the folder now
	askRecheck jobs.Kind = "inbox.recheck" // see AskRecheck
)

// ask is the owner's request: a preview of a folder as a release (empty:
// as it is, from bootleg), or the storing of a planned change.
type ask struct {
	kind            jobs.Kind
	folder, release string
	change          int64
	lane            string              // of askMove
	mode            prepare.PreviewMode // of askPreview
	seen            string              // of askSplit: Splitting.Seen
	old             string              // of PreviewReplace and PreviewJoin: the album the owner saw
	since           *stamp              // of a kept guardedAsks: the folder at the click; else nil
	try             int                 // of askPreview: which retry this is; 0: the owner's click
}

// Writes says whether albums can be stored now: the queue is served, which
// it is not while the read-only switch is on.
func (s *Service) Writes() bool { return s.queue.Serving() }

// AskPreview queues the plan of a folder in auto, preview or bootleg as a
// release, one the search found or one the owner names (an ID or an
// address); from bootleg, with no release, as it is (E-03). With
// PreviewReplace the album old, the one the page names for the folder
// (There.Folder), goes to the trash in the same change (E-10); ErrNoThere
// if the page names another or none; so with PreviewJoin, which adds the
// lacking tracks to that album. It only queues: the queue plans, one
// album after the other.
func (s *Service) AskPreview(folder, release string, mode prepare.PreviewMode, old string) error {
	release = strings.TrimSpace(release)
	if !s.Writes() {
		return ErrReadOnly
	}
	if _, err := s.known(folder); err != nil {
		return err
	}
	if prepare.IsBootleg(folder) && release != "" {
		return ErrBootleg
	}
	if !prepare.IsBootleg(folder) && release == "" {
		return ErrNoRelease
	}
	if release != "" {
		id, ok := musicbrainz.ReleaseID(release)
		if !ok {
			return ErrNoRelease
		}
		release = id
	}
	if mode != prepare.PreviewAdd {
		if err := s.confirm(folder, old, release); err != nil {
			return err
		}
	}
	if mode == prepare.PreviewReplace {
		if err := s.prep.Alone(old); err != nil {
			return err
		}
	}

	return s.enqueue(ask{kind: askPreview, folder: folder, release: release, mode: mode, old: old})
}

// computing says whether a preview of the folder waits or runs.
func (s *Service) computing(folder string) bool {
	return s.queue.Busy(askPreview, folder)
}

// AskStore queues the import of the plan the owner saw. It refuses a change
// that is not the folder's newest preview, and a folder stored before.
func (s *Service) AskStore(folder string, id int64) error {
	if !s.Writes() {
		return ErrReadOnly
	}
	f, err := s.known(folder)
	if err != nil {
		return err
	}
	_, state, err := s.changes.Tried(folder)
	if err != nil {
		return err
	}
	planned, err := s.changes.Planned(folder)
	if err != nil {
		return err
	}
	void, err := s.voided(folder, id)
	if err != nil {
		return err
	}
	if !askable(state) || id == 0 || planned.ID != id || stale(f, planned) || void {
		return ErrNoPlan
	}
	return s.enqueue(ask{kind: askStore, folder: folder, change: id})
}

// askable says whether the owner may import a folder whose import is in this
// state: it has none, or was brought back by an undo and waits for that.
func askable(state model.ChangeState) bool {
	return state == "" || state == model.StateUndone
}

// known returns the stored search of the folder.
func (s *Service) known(folder string) (model.Found, error) {
	found, err := s.matches.All()
	if err != nil {
		return model.Found{}, err
	}
	f, ok := found[folder]
	if !ok {
		return f, ErrNoFolder
	}
	return f, nil
}

// stale says whether the preview no longer holds: it would leave the
// originals in the inbox (made before imports cleared it), or the folder
// was searched again after it was made: a search is stored only when the
// folder was written to. A write shows there once the folder has been
// quiet. Only Kontor's own clock counts; Created has whole seconds.
func stale(f model.Found, planned model.Change) bool { return outdated(f, previewOf(planned)) }

// outdated is stale for what counts of a preview.
func outdated(f model.Found, p model.Preview) bool {
	return !p.Cleared || f.Searched.Unix() > p.Created.Unix()
}

// previewOf is what counts of a planned change.
func previewOf(planned model.Change) model.Preview {
	return model.Preview{ID: planned.ID, Created: planned.Created, Cleared: plan.Cleared(planned)}
}

// enqueue hands the owner's ask to the queue; it ends the wait for a retry of
// the folder, unless the queue refuses it. Reading the folder to assign its
// files by hand changes nothing.
func (s *Service) enqueue(a ask) error {
	if a.kind == askPair {
		return s.add(a)
	}
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()

	waiting := s.claim(a.folder)
	if err := s.add(a); err != nil {
		s.putBack(a.folder, waiting)
		return err
	}
	s.unkeep(waiting)
	return nil
}

// add puts the ask into the queue; a failure is handled as in a pass.
func (s *Service) add(a ask) error {
	since, err := s.clicked(a)
	if err != nil {
		return err
	}
	s.dropped.Delete(a.folder)
	data, err := a.data(since)
	if err != nil {
		return err
	}
	err = s.queue.Add(jobs.Job{Kind: a.kind, Key: a.folder, Data: data, Run: s.runOf(a)})
	if errors.Is(err, jobs.ErrFull) {
		return ErrFull
	}
	return err
}

// takeAsked does one ask, if its search is still stored and the folder still
// holds what it held then and has been quiet (E-06); else the ask is
// dropped and the page shows the form again.
func (s *Service) takeAsked(ctx context.Context, a ask) error {
	s.storing.Lock()
	defer s.storing.Unlock()

	found, err := s.matches.All()
	f, ok := found[a.folder]
	if err != nil || !ok {
		return err
	}
	current, err := s.holding(ctx)
	if err != nil || s.replaced(a, current) {
		return err
	}
	// A search is stored only once its folder was quiet (refresh), and a
	// moved one with what the move left (carry), so the same files still
	// there mean nobody wrote since.
	if unit, ok := current[f.Folder]; !ok || !same(f, unit) {
		slog.Warn("ask dropped: folder changed or not quiet", "folder", a.folder)
		return nil
	}
	switch a.kind {
	case askPreview:
		return s.previewLocked(ctx, f, a)
	case askStore:
		return s.storeLocked(ctx, f, a.change)
	case askSplit:
		return s.splitLocked(ctx, f, a.seen)
	case askSearch:
		return s.searchLocked(ctx, f)
	case askPair:
		return s.pairLocked(ctx, f, a.release)
	case askVoid:
		return s.voidPreviews(f.Folder)
	}
	return s.shelveLocked(ctx, f, a)
}

// previewLocked plans an import and keeps the plan, unless an import
// holds the folder. What fails on the album is stored as its problem; what
// fails as MusicBrainz is busy is tried again, see retry.go.
func (s *Service) previewLocked(ctx context.Context, f model.Found, a ask) error {
	release, mode, old := a.release, a.mode, a.old
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil || !askable(state) {
		return err
	}
	// The row may have changed since the ask: the album replaced or completed
	// is the one the page names now, as the owner saw it.
	if mode != prepare.PreviewAdd {
		err = s.confirm(f.Folder, old, release)
	}
	if err == nil {
		_, err = s.planImport(ctx, f.Folder, release, model.OriginOwner, mode, old)
	}
	if last := s.changes.Known(); !last.Asked || last.Err != nil {
		s.recheck() // else the new preview is not ready to be stored
	}
	if err != nil || f.Problem == "" {
		failed := s.outcome(ctx, f, workPreview, err, retryNever)
		if failed != nil || !errors.Is(err, musicbrainz.ErrBusy) {
			return failed
		}
		return s.retryLaterOn(a)
	}

	// A plan that works lifts the problem an earlier try left.
	f.Problem, f.Existing = "", ""
	if err := s.matches.Set(f); err != nil {
		return err
	}
	return s.outcome(ctx, f, workPreview, nil, retryNever)
}

// storeLocked carries out the plan the owner saw, if it is still the
// newest and the folder was not imported meanwhile.
func (s *Service) storeLocked(ctx context.Context, f model.Found, id int64) error {
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil || !askable(state) {
		return err
	}
	planned, err := s.changes.Planned(f.Folder)
	if err != nil {
		return err
	}
	void, err := s.voided(f.Folder, id)
	if err != nil {
		return err
	}
	if planned.ID != id || stale(f, planned) || void {
		slog.Warn("ask dropped: not the latest preview, or the folder changed since", "folder", f.Folder, "change", id)
		return nil
	}

	// Before each album, as in importLocked.
	if err := s.changes.InboxWritable(); err != nil {
		return err
	}
	if err := s.changes.Apply(id); err != nil {
		return s.refusedStore(ctx, f, planned, err)
	}
	slog.Info("album import done", "folder", f.Folder)
	return s.leftovers(ctx, f, planned)
}

// refusedStore handles a preview that could not be stored. One whose folder
// another album of the name took since is offered no longer, if a new one
// would go elsewhere (S-06).
func (s *Service) refusedStore(ctx context.Context, f model.Found, planned model.Change, err error) error {
	taken := new(change.TakenError)
	if !errors.As(err, &taken) {
		return s.outcome(ctx, f, workImport, err, retryLater)
	}
	moves, failed := s.prep.Renames(f.Folder, planned)
	if failed != nil || !moves {
		return s.outcome(ctx, f, workImport, err, retryLater)
	}
	if err := s.voidPreviews(f.Folder); err != nil {
		return err
	}
	f.Problem, f.Existing = namesakeProblem, taken.Folder
	return s.matches.Set(f)
}

// leftProblem marks a folder that holds only what an import left behind.
const leftProblem = "import: these files stayed behind, the library has them already"

// leftOutProblem marks a folder that holds what the owner said does not
// belong to the album he imported (E-08).
const leftOutProblem = "import: these files stayed behind, you left them out of the album"

// leftJoinProblem is leftOutProblem after completing an album: what it has
// stayed too.
const leftJoinProblem = "import: these files stayed behind, you left them out or the library has them"

// namesakeProblem marks a preview refused as another album of the name came
// into its folder since it was made: a new one gets what tells them apart.
const namesakeProblem = "import: another album took this folder meanwhile; a new preview adds what tells them apart"

// leftovers notes what an import left of its folder. The tracks joining
// left on purpose, or the owner, wait for him until the folder is written to
// again.
// Else, also when a file came meanwhile, the search is forgotten, and what
// is there is searched anew.
func (s *Service) leftovers(ctx context.Context, f model.Found, done model.Change) error {
	current, err := s.holding(ctx)
	if err != nil {
		return err
	}

	taken := 0
	for _, step := range done.Steps {
		if plan.Clearing(step) {
			taken++
		}
	}
	unit, ok := current[f.Folder]
	out, err := s.leftOut(f.Folder, done)
	if err != nil {
		return err
	}
	if !ok || (len(done.Joins) == 0 && !out) || unit.Files != f.Files-taken {
		return s.matches.Drop([]string{f.Folder})
	}

	f.Changed, f.Files, f.Bytes = unit.Changed, unit.Files, unit.Bytes
	f.Problem, f.Existing = leftProblem, ""
	if out {
		f.Problem = leftOutProblem
		if len(done.Joins) > 0 {
			f.Problem = leftJoinProblem
		}
		if err := s.matches.DropPairing(f.Folder); err != nil {
			return err
		}
	}
	// Searched: a row that was moved would be searched over the mark.
	f.Tries = max(f.Tries, 1)
	f.Damaged, f.Misnamed = nil, nil // may name files that are gone; the next pass checks anew
	return s.matches.Set(f)
}

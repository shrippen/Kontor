package inbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

var (
	// ErrNoLane means the target is none of auto, preview, prepare and bootleg.
	ErrNoLane = model.BadInput("no such lane: auto, preview, prepare or bootleg")
	// ErrNoShelve means the folder cannot be moved or thrown away now: a
	// preview of it waits or runs, or it lies in the lane already.
	ErrNoShelve = model.Unavailable("this folder cannot be moved or deleted now")
)

// AskMoves queues the move of each folder to another lane (E-11), also
// one that is imported already. A folder that cannot be moved (unknown, a
// preview waits or runs, already in the lane) or finds the queue full is
// skipped and counted.
func (s *Service) AskMoves(folders []string, lane string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	if !slices.Contains(listed, lane) {
		return 0, 0, ErrNoLane
	}
	return s.askShelves(folders, ask{kind: askMove, wish: wish{Lane: lane}})
}

// AskTrash queues the folders to be put in the trash (E-11); never gone
// for good. Skipped and counted as AskMoves does.
func (s *Service) AskTrash(folders []string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	return s.askShelves(folders, ask{kind: askTrash})
}

// Shelving is what a move or the trash would do with one folder, as the
// owner is told before it is asked for.
type Shelving struct {
	Folder string
	To     string // "inbox/<lane>/<name>"; "" for the trash
	Skip   string // why it is left out, else ""
}

// ShowMoves tells what AskMoves would do with the folders, from the
// database alone: no file is read, nothing is queued.
func (s *Service) ShowMoves(folders []string, lane string) ([]Shelving, error) {
	if !s.Writes() {
		return nil, ErrReadOnly
	}
	if !slices.Contains(listed, lane) {
		return nil, ErrNoLane
	}
	return s.show(folders, ask{kind: askMove, wish: wish{Lane: lane}})
}

// ShowTrash tells what AskTrash would do with the folders.
func (s *Service) ShowTrash(folders []string) ([]Shelving, error) {
	if !s.Writes() {
		return nil, ErrReadOnly
	}
	return s.show(folders, ask{kind: askTrash})
}

func (s *Service) show(folders []string, a ask) ([]Shelving, error) {
	var out []Shelving
	for _, folder := range distinct(folders) {
		a.folder = folder
		why, err := s.refusal(a)
		if err != nil {
			return nil, err
		}
		row := Shelving{Folder: folder, Skip: why}
		if a.kind == askMove {
			row.To = "inbox/" + plan.InLane(folder, a.Lane).Rel
		}
		out = append(out, row)
	}
	return out, nil
}

func (s *Service) askShelves(folders []string, a ask) (taken, skipped int, err error) {
	return s.askEach(folders, func(folder string) error {
		a.folder = folder
		return s.askShelf(a)
	})
}

func (s *Service) askShelf(a ask) error {
	why, err := s.refusal(a)
	if err != nil {
		return err
	}
	if why != "" {
		return ErrNoShelve
	}
	return s.enqueue(a)
}

// Why a folder is left out of a move or of the trash; the texts of the
// pages are inbox.skip.<why>.
const (
	skipUnknown   = "unknown"   // no search of it is stored
	skipComputing = "computing" // a preview of it waits or runs
	skipImported  = "imported"  // it has an import: only the trash takes it
	skipSameLane  = "samelane"  // it lies in the target lane already
	skipTaken     = "taken"     // the target lane has a folder of that name
	skipRunning   = "running"   // a change of it runs or is stuck: not now
)

// refusal says why the ask cannot be queued, or "". It reads only the
// database, so a page may call it. A folder the database does not know
// (one the search has not stored) may still fail later, as a problem.
func (s *Service) refusal(a ask) (string, error) {
	found, err := s.matches.All()
	if err != nil {
		return "", err
	}
	if _, ok := found[a.folder]; !ok {
		return skipUnknown, nil
	}
	if s.computing(a.folder) {
		return skipComputing, nil
	}
	_, state, err := s.changes.Tried(a.folder)
	if err != nil {
		return "", err
	}

	if state.Open() {
		return skipRunning, nil
	}
	if a.kind == askTrash {
		return "", nil
	}
	if model.LiesBelow(a.folder, a.Lane) {
		return skipSameLane, nil
	}
	to := plan.InLane(a.folder, a.Lane).Rel
	if _, ok := found[to]; ok || s.rules.ForBooks(to) {
		return skipTaken, nil
	}

	// Its import is tied to its place in the inbox: the lock against a
	// second import and the mark "stored" go with the path.
	if state == model.StateApplied {
		return skipImported, nil
	}
	return "", nil
}

// shelveLocked moves a folder to another lane or to the trash, unless a
// change of it is running or stuck. What fails on the folder is stored as
// its problem. The folder is searched anew where it lies now, and a
// preview of the owner for the old place can no longer be stored.
func (s *Service) shelveLocked(ctx context.Context, f model.Found, a ask) error {
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil {
		return err
	}
	if a.kind == askMove && state == model.StateApplied {
		slog.Warn("ask dropped: the folder has an import", "folder", f.Folder)
		return nil
	}
	if state.Open() {
		slog.Warn("ask dropped: a change of the folder is not over", "folder", f.Folder)
		return nil
	}
	if err := s.changes.InboxWritable(); err != nil {
		return err
	}

	what, to := workMove, plan.InLane(f.Folder, a.Lane)
	if a.kind == askTrash {
		what, to = workDelete, plan.InTrash(f.Folder, time.Now())
	}
	err = s.shelve(ctx, f, to, a.kind)
	if errors.Is(err, errWritten) {
		slog.Warn("ask dropped: folder changed or not quiet", "folder", f.Folder)
		return nil
	}
	if err != nil {
		return s.outcome(ctx, f, what, err, retryNever)
	}
	slog.Info("album "+string(what)+" done", "folder", f.Folder)
	if a.kind == askMove {
		if err := s.carry(ctx, f, to.Rel); err != nil {
			return err
		}
	}
	return s.matches.Drop([]string{f.Folder})
}

// unsearched as Tries marks the row of a moved folder until it is searched
// where it lies now.
const unsearched = 0

// carry stores the row of a moved folder under its new name if it holds
// hits of the sound, as AcoustID may not be asked again (E-16), or a tie (see
// keepEarlier). A move sets the
// ctime the time of the last write is read from, so the row takes what the
// folder has now: any write after it shows.
func (s *Service) carry(ctx context.Context, f model.Found, to string) error {
	kept := func(c model.Candidate) bool { return c.ByFingerprint || c.Tied }
	if !slices.ContainsFunc(f.Candidates, kept) {
		return nil
	}
	current, err := s.holding(ctx)
	if err != nil {
		return err
	}
	f.Folder, f.Changed, f.Tries = to, current[to].Changed, unsearched
	f.Searched = time.Now() // a preview of an earlier folder of this name is stale
	f.Problem, f.Existing = model.FolderProblem{}, ""
	// The row shows at once: a bootleg warns of the library with it.
	if prepare.IsBootleg(to) {
		_ = s.readBootleg(f) // said there
	}
	return s.matches.Set(f)
}

// errWritten means the folder was written to after its ask was checked.
var errWritten = errors.New("the folder was written to")

// shelve plans and carries out the move of every file of an inbox folder. A
// move to a lane needs the folder as searched still: carry takes what is
// there afterwards for it, and reading the sums takes a while. Later writes
// are refused by the sums.
func (s *Service) shelve(ctx context.Context, f model.Found, to model.Place, kind jobs.Kind) error {
	held, err := change.Held(ctx, s.folders, model.Place{Root: model.RootInbox, Rel: f.Folder})
	if err != nil {
		return err
	}
	if kind == askMove {
		current, err := s.holding(ctx)
		if err != nil {
			return err
		}
		if unit, ok := current[f.Folder]; !ok || !same(f, unit) {
			return errWritten
		}
	}
	planned, err := plan.Shelve(f.Folder, held, to)
	if err != nil {
		return err
	}
	if planned, err = s.changes.Preview(planned, model.OriginOwner); err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	return s.changes.Apply(planned.ID)
}

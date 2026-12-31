package inbox

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
)

const (
	// autoLane is the inbox folder whose sure albums import themselves (E-01).
	autoLane = model.LaneAuto
	// previewLane is the inbox folder whose albums are searched and wait.
	previewLane = model.LanePreview
)

// importSure imports each album in auto whose best release is sure, as
// that release, once. It takes only a folder that holds what it held at
// its search and has been quiet since (E-06). A folder imported before,
// or whose import was undone, waits for the owner; so does one whose
// import failed on the album: the reason is stored as its problem until
// the folder changes. So does one with a preview of the owner's (planned
// by an ask, origin owner): it waits for "Einlagern" or a new plan; what
// an import of its own left planned does not hold it. A failure to reach MusicBrainz is tried again on
// the next pass. The imported files leave the inbox (LASTENHEFT O-7).
//
// It imports nothing while folders of the library cannot be read: the album may lie
// in one of them. Nor after a copy of the database was put back, until the owner says so.
func (s *Service) importSure(ctx context.Context, now time.Time, current map[string]model.Found) error {
	if resting, err := s.changes.Resting(); err != nil || resting {
		return err
	}
	shut, err := s.albums.Shut()
	if err != nil {
		return err
	}
	if shut = shut.Told(); len(shut) > 0 {
		slog.Warn("nothing is imported by itself while folders of the library cannot be read", "folders", shut)
		return nil
	}
	found, err := s.matches.All()
	if err != nil {
		return err
	}
	for _, f := range ready(found, current, now, s.rules) {
		// Stopped: no further album. One whose answers are kept asks nobody
		// who would tell.
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// A preview of the owner holds the folder: it waits for "Einlagern".
		planned, err := s.changes.Planned(f.Folder)
		if err != nil {
			return err
		}
		if planned.ID != 0 {
			continue
		}
		// So does a choice of files and tracks, also before its preview (E-08).
		choices, err := s.choices()
		if err != nil {
			return err
		}
		if p, ok := choices[f.Folder]; ok && p.Of(f) {
			continue
		}
		if err := s.importOnce(ctx, f, f.Candidates[0].ReleaseID); err != nil {
			return err
		}
	}
	return nil
}

// importOnce imports a folder as a release unless an import of it was
// tried before. One import runs at a time, so the owner's ask and a pass
// never take the same folder twice.
func (s *Service) importOnce(ctx context.Context, f model.Found, release string) error {
	s.storing.Lock()
	defer s.storing.Unlock()
	return s.importLocked(ctx, f, release)
}

var (
	// errThere means the library holds an album of the release already.
	errThere = errors.New("this release is in the library already")
	// errNamed means it holds one of the same artist and title.
	errNamed = errors.New("an album of this name is in the library already")
)

// importLocked is importOnce with storing held.
func (s *Service) importLocked(ctx context.Context, f model.Found, release string) error {
	id, _, err := s.changes.Tried(f.Folder)
	if err != nil {
		return err
	}
	// What the owner asked for the folder goes first, e.g. to the trash.
	if id != 0 || s.asksFor(f.Folder) > 0 || s.isParked(f.Folder) {
		return nil
	}

	// Files of several albums are no album: the folder waits for the
	// owner, who may still store it by choice (E-12). A search made
	// before the albums were kept has none: they come from the files.
	if f.Albums == nil {
		if f.Albums, err = s.prep.AlbumsOf(f.Folder); err != nil {
			return s.outcome(ctx, f, workImport, err, retryLater)
		}
		if err := s.matches.Set(f); err != nil {
			return err
		}
	}
	if mixed(f) {
		return nil
	}

	// This album is in the library already: the folder waits for the
	// owner (E-10).
	if f.Problem, err = s.present(f, release); err != nil {
		return err
	}
	if f.Problem != "" {
		return s.matches.Set(f)
	}

	// Before each album: the library or the inbox not mounted is no album's
	// fault, and a preview made then would be left behind.
	if err := s.changes.InboxWritable(); err != nil {
		return err
	}
	s.importing.Store(&f.Folder)
	defer s.importing.Store(nil)
	return s.importOne(ctx, f, release)
}

// present says where the library holds an album of the release, or one of
// the same artist and title: another edition, or a better copy of it (Z-05).
// Empty when it holds none.
func (s *Service) present(f model.Found, release string) (string, error) {
	there, err := s.albums.OfRelease(release)
	if err != nil {
		return "", err
	}
	if len(there) > 0 {
		return errThere.Error() + ": " + there[0], nil
	}

	for _, c := range f.Candidates {
		if c.ReleaseID != release {
			continue
		}
		names := map[string]bool{}
		for _, name := range namesOf(c) {
			names[name] = true
		}
		named, err := s.named(names)
		if err != nil {
			return "", err
		}
		for _, folders := range named {
			return errNamed.Error() + ": " + folders[0], nil
		}
		return "", nil
	}
	return "", nil
}

// ready returns the stored searches in auto that are sure, whole, without a
// problem, and still match the folder, which has been quiet.
func ready(found, current map[string]model.Found, now time.Time, rules prepare.Rules) []model.Found {
	var out []model.Found
	for _, folder := range slices.Sorted(maps.Keys(found)) {
		if f := found[folder]; takes(f, rules.Sure) && settled(f, current, now, rules.Quiet) {
			out = append(out, f)
		}
	}
	return out
}

// takes says whether a search in auto is one a pass imports without being asked, once
// the folder has been quiet: sure, whole and without a problem. A folder moved there
// is searched first.
func takes(f model.Found, sure int) bool {
	var best model.Candidate
	if len(f.Candidates) > 0 {
		best = f.Candidates[0]
	}
	return len(doubts(f, best, sure)) == 0
}

// mixed says whether the files of a folder belong to several albums (E-12).
func mixed(f model.Found) bool { return len(f.Albums) > 1 }

// settled says whether a folder still holds what its search saw and has
// been quiet (E-06).
func settled(f model.Found, current map[string]model.Found, now time.Time, quiet time.Duration) bool {
	unit, ok := current[f.Folder]
	return ok && same(f, unit) && now.Sub(unit.Changed) >= quiet
}

// isSure says whether the best release of a search is sure. An album that
// lacks tracks never is: it waits for the owner (E-09). So does one whose
// release only the sound told, with tags that name no album or artist.
func isSure(f model.Found, sure int) bool {
	return len(f.Candidates) > 0 && prepare.SureOne(f.Candidates[0], sure)
}

// isHit says whether a search ended in a release the owner only has to take or
// choose: sure, or kept from it by a tie alone.
func isHit(f model.Found, sure int) bool {
	if len(f.Candidates) == 0 {
		return false
	}
	best := f.Candidates[0]
	best.Tied = false
	return prepare.SureOne(best, sure)
}

// importOne imports one album as a release, or with its own tags when
// release is empty. What fails on the album is stored as its problem;
// ctx ending and a library that cannot be written stop the pass.
func (s *Service) importOne(ctx context.Context, f model.Found, release string) error {
	if err := s.importAs(ctx, f.Folder, release); err != nil {
		return s.outcome(ctx, f, workImport, err, retryLater)
	}
	slog.Info("album import done", "folder", f.Folder)

	// The folder left the inbox: a new one of its name starts afresh.
	return s.matches.Drop([]string{f.Folder})
}

// retry says whether work that failed at MusicBrainz comes again.
type retry int

const (
	// retryLater is a pass: the next one tries the folder again.
	retryLater retry = iota
	// retryNever is an ask of the owner: it is never repeated, so the
	// failure is shown as the folder's problem.
	retryNever
)

// The kinds of work on an album; the problem of a failed one begins with its
// name: "import: no space".
const (
	workImport  = "import"
	workPreview = "preview"
	workMove    = "move"
	workDelete  = "delete"
	workSplit   = "split"
)

// Attempted says whether the folder's problem is one of work tried on the album,
// not of its search, nor why a pass left it, nor what an import left behind.
func (r Result) Attempted() bool {
	if r.Problem == leftProblem || r.Problem == leftOutProblem || r.Problem == leftJoinProblem {
		return false
	}

	what, _, _ := strings.Cut(r.Problem, ":")
	return slices.Contains([]string{workImport, workPreview, workMove, workDelete, workSplit}, what)
}

// outcome handles the end of the work "what" on one album. ctx ending, an
// inbox that went and a library that cannot be written stop the pass. A failure to reach
// MusicBrainz is tried again later (retryLater). What else fails on the
// album is stored as its problem.
func (s *Service) outcome(ctx context.Context, f model.Found, what string, err error, again retry) error {
	if away := s.wentAway(ctx, err); away != nil {
		return away
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case change.Unwritable(err):
		s.refuse(err)
		return err
	case err == nil:
		slog.Info("album "+what+" done", "folder", f.Folder)
		return nil
	case again == retryLater && prepare.Transient(err):
		slog.Warn(what+" an album; trying again later", "folder", f.Folder, "err", err)
		if what == workImport {
			s.noteReimport(f)
		}
		return nil
	}

	slog.Warn(what+" an album", "folder", f.Folder, "err", err)
	f.Problem = what + ": " + err.Error()
	// A pipe that came after the search is said like one the search found.
	if errors.Is(err, files.ErrOdd) {
		if name, _ := s.oddIn(f.Folder); name != "" {
			f.Problem, f.Damaged, f.Misnamed = oddProblem+name, nil, nil
		}
	}
	// Nothing was tried: the folder waits for the owner to mend the file.
	if unfit, ok := errors.AsType[*change.UnfitError](err); ok && unfit.Tag != "" {
		f.Problem = unfitProblem + unfit.File + "/" + unfit.Tag
	}
	if kept, ok := errors.AsType[*change.KeptError](err); ok {
		f.Problem = keptProblem + string(kept.Format) + "/" + kept.File
	}
	if ending, ok := errors.AsType[*change.EndingError](err); ok {
		f.Problem = oldProblem + ending.File
	}
	if taken := new(change.TakenError); errors.As(err, &taken) {
		f.Existing = taken.Folder
	}
	return s.matches.Set(f)
}

// wentAway is why work failed with err if the disk of the inbox went during it:
// then the album did not fail.
func (s *Service) wentAway(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return nil
	}
	return s.inboxThere()
}

// importAs plans the import of a folder as a release and carries it out.
func (s *Service) importAs(ctx context.Context, folder, releaseID string) error {
	p, err := s.Preview(ctx, folder, releaseID, model.OriginAuto)
	if err != nil {
		return err
	}
	return s.changes.Apply(p.Change.ID)
}

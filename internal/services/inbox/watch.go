package inbox

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
)

// searched are the inbox folders whose albums are looked up on their own;
// those in prepare on a slower beat (waiting.go).
var searched = []string{autoLane, previewLane}

// listed are the inbox folders whose albums the inbox page shows: bootleg
// is never searched, its albums keep their own tags (E-03).
var listed = append(slices.Clone(searched), waitLane, prepare.BootlegLane)

// Pass searches each album folder in auto and preview that is new or
// written to since its last search, once it has been quiet, and stores
// up to five releases, five more its source names and, with none of them sure,
// five its sound tells; one in bootleg it stores unsearched. Folders gone
// from the inbox are forgotten. In
// mode AlsoImport it then imports what is sure in auto. Last come a few
// folders of prepare. now is the time to measure quiet against.
func (s *Service) Pass(ctx context.Context, now time.Time, mode Mode) error {
	current, err := s.refresh(ctx, now)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.stall(err)
	if errors.Is(err, change.ErrInbox) {
		s.stall(unreadable(err)) // gone mid-pass: AskRecheck reads the inbox again
	}
	if err != nil {
		return err
	}
	s.resumeParked() // the inbox was just read
	// What fails on the library holds up no search.
	var imported error
	if mode == AlsoImport {
		imported = s.importSure(ctx, now, current)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err = errors.Join(imported, s.searchWaiting(ctx, now, current))
	if mode == AlsoImport {
		s.recheck() // last, as the searches matter more; it waits for no writer
	}
	return err
}

// refresh does the search, except in prepare, and returns what each folder holds now.
func (s *Service) refresh(ctx context.Context, now time.Time) (map[string]model.Found, error) {
	current, shut, err := s.seeing(ctx)
	if err != nil {
		return nil, unreadable(err)
	}
	stored, err := s.matches.All()
	if err != nil {
		return nil, err
	}

	if err := s.lookAgainAt(stored, current); err != nil {
		return nil, err
	}

	s.keepLanes(shut)
	s.forget(current, shut.Set())
	if err := s.keepShut(shut, stored, now); err != nil {
		return nil, err
	}
	// Before the searches, so that a row comes with its picture.
	if err := s.keepCovers(ctx, now, current, shut); err != nil {
		return nil, err
	}

	left := waitBatch
	for _, folder := range slices.Sorted(maps.Keys(current)) {
		unit := current[folder]
		if waits(folder) || now.Sub(unit.Changed) < s.rules.Quiet {
			continue
		}
		if same(stored[folder], unit) && stored[folder].Tries != unsearched {
			if err := s.complete(ctx, stored[folder]); err != nil {
				return nil, err
			}
			if left, err = s.hearAgain(ctx, stored[folder], now, left); err != nil {
				return nil, err
			}
			continue
		}
		if _, err := s.store(ctx, unit, stored[folder], now, prepare.AskKept); err != nil {
			return nil, err
		}
	}

	return current, s.matches.Drop(goneFrom(stored, current, shut))
}

// goneFrom lists the folders of what is kept that are gone from the inbox; one
// that cannot be looked into is not gone.
func goneFrom[T any](kept map[string]T, current map[string]model.Found, shut model.Shut) (gone []string) {
	set := shut.Set()
	for folder := range kept {
		if _, ok := current[folder]; !ok && !set.Touches(folder) {
			gone = append(gone, folder)
		}
	}
	return gone
}

// hearAgain searches a folder again whose sound could not be asked about,
// while a pass has some left, and returns how many are.
func (s *Service) hearAgain(ctx context.Context, f model.Found, now time.Time, left int) (int, error) {
	if left == 0 {
		return left, nil
	}
	due, err := s.due(f, now)
	if err != nil || !due {
		return left, err
	}
	_, err = s.again(ctx, f, now)
	return left - 1, err
}

// complete adds to a stored search what was not kept when it was made.
func (s *Service) complete(ctx context.Context, f model.Found) error {
	if prepare.IsBootleg(f.Folder) {
		// Read again after a restart, a pipe may show that no list of files does.
		if err := s.readBootleg(f); errors.As(err, new(*scan.OddError)) && (Result{Found: f}).Odd() == "" {
			f.Problem, f.Damaged, f.Misnamed = problemOf(err), nil, nil
			return s.matches.Set(f)
		}
	}
	if (Result{Found: f}).Odd() != "" {
		return nil // not read, so not checked
	}
	if err := s.keepAlbums(f); err != nil {
		return err
	}
	if err := s.keepMisnamed(f); err != nil {
		return err
	}
	return s.keepDamaged(ctx, f)
}

// keepAlbums gives a stored search that lacks them (made before they were
// kept, E-12) the albums its files belong to, or the files of each; the
// search stays as it was. One that could not read the folder leaves them not
// known, until it changes or a search is asked for.
func (s *Service) keepAlbums(f model.Found) error {
	lacksFiles := mixed(f) && f.Albums[0].Files == ""
	unread := f.Albums == nil && f.Problem.Any()
	if (f.Albums != nil && !lacksFiles) || unread || prepare.IsBootleg(f.Folder) {
		return nil
	}
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: f.Folder})
	var albums []model.Group
	if err == nil {
		albums, err = s.prep.PartsOf(f.Folder, found.Tracks)
	}
	if err != nil {
		slog.Warn("tell the albums of an inbox folder", "folder", f.Folder, "err", err)
		if f.Albums != nil {
			return nil // known, but for the files of each
		}
		if err := s.inboxThere(); err != nil {
			return err
		}
		failed := f
		failed.Problem = problemOf(err) // so it is not read on every pass
		return s.matches.SetSearch(f, failed)
	}
	if lacksFiles {
		return s.matches.SetFiles(f.Folder, albums)
	}
	// Read with them, the sound tells "no album named" from "not read".
	read := f
	read.Albums = albums
	if read.Sound.Tracks == 0 {
		read.Sound = model.SoundOf(found.Tracks, 0)
	}
	return s.matches.SetAlbums(f, read)
}

// keepMisnamed looks at the endings of a stored search that was made before
// they were looked at (#288).
func (s *Service) keepMisnamed(f model.Found) error {
	if f.Misnamed != nil {
		return nil
	}
	misnamed := s.misnamed(f.Folder)
	if misnamed == nil {
		return nil // the next pass tries again
	}
	return s.matches.SetMisnamed(f.Folder, misnamed)
}

// keepDamaged checks the files of a stored search that was made before
// they were checked, or whose check failed (E-13).
func (s *Service) keepDamaged(ctx context.Context, f model.Found) error {
	if f.Damaged != nil {
		return nil
	}
	damaged := s.damaged(ctx, f.Folder)
	if damaged == nil {
		return ctx.Err()
	}
	return s.matches.SetDamaged(f.Folder, damaged)
}

// damaged lists the files of an inbox folder that are not whole; nil if
// they could not be read.
func (s *Service) damaged(ctx context.Context, folder string) []model.Damaged {
	out, err := scan.Damaged(ctx, s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		slog.Warn("check the files of an inbox folder", "folder", folder, "err", err)
		return nil
	}
	return out
}

// misnamed lists the files of an inbox folder whose extension does not fit
// their content (#288); they stay as they are until the import.
func (s *Service) misnamed(folder string) []model.Misnamed {
	out, err := scan.MisnamedIn(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		slog.Warn("look at the endings of an inbox folder", "folder", folder, "err", err)
	}
	return out
}

// holding scans the inbox and returns what each folder of music holds now, but for
// those not all of which can be seen.
func (s *Service) holding(ctx context.Context) (map[string]model.Found, error) {
	current, _, err := s.seeing(ctx)
	return current, err
}

// Mode says whether Watch also imports.
type Mode int

const (
	// OnlySearch searches and imports nothing, as while the read-only
	// switch is on: an import would fail and wait for the owner.
	OnlySearch Mode = iota
	// AlsoImport imports what is sure in auto after each search (E-01).
	AlsoImport
)

// OnPass has begin told of each pass of Watch, and its done once that is
// over. Call it before Watch.
func (s *Service) OnPass(begin func() (done func())) { s.onPass = begin }

// Watch searches new albums in auto and preview, and lists those in
// bootleg, until ctx ends: at
// start, once the folders are quiet after the last write, and every so often; in mode
// AlsoImport it then imports what is sure in auto. What the owner asks for
// waits in the queue, which is served apart.
func (s *Service) Watch(ctx context.Context, mode Mode) {
	watch.Follow(ctx, s.watched(), s.rules.Quiet, func() {
		if s.onPass != nil {
			defer s.onPass()()
		}
		// Once there is something in it, the inbox can be told from an empty
		// mount point. That this fails holds up no search.
		if err := s.changes.MarkInbox(listed...); err != nil {
			slog.Warn("mark the inbox", "err", err)
		}
		if err := s.Pass(ctx, time.Now(), mode); err != nil && ctx.Err() == nil {
			slog.Error("search the inbox", "err", err)
		}
	})
}

// watched are the folders whose writes are waited for: auto and preview; bootleg
// is listed on the beat only (owner, E-06).
func (s *Service) watched() []string {
	var roots []string
	for _, lane := range searched {
		root, err := s.folders.Abs(model.Place{Root: model.RootInbox, Rel: lane})
		if err != nil {
			slog.Warn("a folder of the inbox is not watched", "folder", lane, "err", err)
			continue
		}
		roots = append(roots, root)
	}
	return roots
}

// same says whether a folder holds what it held at its last search: no
// write since, and as many files of the same size (a file deleted).
func same(last, now model.Found) bool {
	if last.BeforeM4B && now.HasM4B && last.Problem.Kind != model.ProblemLeft {
		return false
	}
	return last.Changed.Equal(now.Changed) && last.Files == now.Files && last.Bytes == now.Bytes
}

// reply is what a search of a folder brought.
type reply struct {
	out        outcome
	candidates []model.Candidate
	seen       prepare.Seen
	problem    model.FolderProblem // why the folder itself cannot be searched
}

// lookUp asks for the releases of a folder, at its first search and each one
// after it. A failure of MusicBrainz (busy, gone, refusing) is only logged and
// noted, so the next run tries again: out is missed, and nothing is to keep.
func (s *Service) lookUp(ctx context.Context, unit model.Found, now time.Time, fresh prepare.Freshness) (reply, error) {
	taken, err := s.takenFrom(unit.Folder)
	if err != nil {
		return reply{}, err
	}
	candidates, seen, err := s.look(ctx, unit.Folder, fresh)
	got := reply{out: answered, candidates: candidates, seen: seen}
	switch {
	case ctx.Err() != nil:
		return reply{}, ctx.Err()
	case prepare.FolderFault(err): // e.g. no audio files, a file not readable
		got.out, got.problem = notAsked, problemOf(err)
	case err != nil:
		slog.Warn("search inbox folder", "folder", unit.Folder, "err", err)
		s.miss(unit, now, taken)
		return reply{out: missed}, nil
	}
	s.unmiss(unit.Folder)
	return got, nil
}

// store searches one folder and keeps what it found, or why the folder
// cannot be searched, until the folder changes.
// before is the stored row: of the same files, see keepEarlier.
func (s *Service) store(ctx context.Context, found, before model.Found, now time.Time, fresh prepare.Freshness) (outcome, error) {
	found.Searched, found.Tries = now, 1
	if prepare.IsBootleg(found.Folder) {
		if err := s.readBootleg(found); errors.As(err, new(*scan.OddError)) {
			found.Problem = problemOf(err)
		}
		return notAsked, s.keepFound(ctx, found) // listed, never searched
	}
	got, err := s.lookUp(ctx, found, now, fresh)
	if err != nil || got.out == missed {
		return got.out, err
	}
	if got.problem.Any() {
		found.Problem = got.problem
	}
	candidates := got.candidates
	if unchanged(before, found) {
		candidates = keepEarlier(&found, before, candidates, got.seen, s.rules.Sure)
	}
	found.Candidates, found.Sound, found.Albums, found.Unheard = candidates, got.seen.Sound, got.seen.Albums, got.seen.Unheard
	return got.out, s.keepFound(ctx, found)
}

// keepFound checks the files of a searched folder, reports a sure hit and
// stores its row. The check
// comes last: a search that failed would have read them for nothing.
func (s *Service) keepFound(ctx context.Context, found model.Found) error {
	// What was not read does not count as checked, and so is not imported.
	if (Result{Found: found}).Odd() == "" {
		found.Damaged = s.damaged(ctx, found.Folder)
		found.Misnamed = s.misnamed(found.Folder)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// What failed as the disk went is not the folder's fault: keep nothing.
	if err := s.inboxThere(); err != nil {
		return err
	}
	// Reported first, as in searchAgain.
	if err := s.report(found); err != nil {
		return err
	}
	return s.matches.Set(found)
}

// units gives each album folder below auto, preview and bootleg what it holds:
// "auto/Ann - Fog/CD2/01.flac" counts for "auto/Ann - Fog". bare counts
// too: a cover still being copied.
func units(albums, bare map[string][]model.File) map[string]model.Found {
	out := map[string]model.Found{}
	for _, list := range []map[string][]model.File{albums, bare} {
		for folder, files := range list {
			name, ok := unitOf(folder)
			if !ok {
				continue
			}
			unit := out[name]
			unit.Folder = name
			for _, f := range files {
				unit.Changed = latest(unit.Changed, f.Touched)
				unit.Files++
				unit.Bytes += f.Size
				unit.HasM4B = unit.HasM4B || strings.EqualFold(path.Ext(f.Name), ".m4b")
			}
			out[name] = unit
		}
	}

	// A folder that only holds no music is no album to search.
	for name := range out {
		if !holdsAudio(name, albums) {
			delete(out, name)
		}
	}
	return out
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func unitOf(folder string) (string, bool) {
	parts := strings.SplitN(folder, "/", 3)
	if len(parts) < 2 || !slices.Contains(listed, parts[0]) {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}

func holdsAudio(unit string, albums map[string][]model.File) bool {
	for folder := range albums {
		if folder == unit || strings.HasPrefix(folder, unit+"/") {
			return true
		}
	}
	return false
}

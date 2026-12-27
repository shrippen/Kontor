package inbox

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

const (
	// waitLane is the inbox folder for albums MusicBrainz does not know
	// yet: they are searched again and again (E-04).
	waitLane = "prepare"
	// waitBatch is how many folders of prepare one pass searches. A search
	// takes some seconds, and auto must not wait for a hundred of them.
	waitBatch = 10
)

// waits says whether an inbox folder lies in prepare.
func waits(folder string) bool { return strings.HasPrefix(folder, waitLane+"/") }

// searchWaiting searches the folders of prepare that are new, were written
// to or are due again, a few in each pass. It ends early when the searches
// fail one after another.
func (s *Service) searchWaiting(ctx context.Context, now time.Time, current map[string]model.Found) error {
	for _, folder := range s.missedFolders() {
		if _, ok := current[folder]; !ok {
			s.unmiss(folder)
		}
	}
	turns, err := s.turns(ctx, now, current)
	if err != nil {
		return err
	}

	searched, inRow := 0, 0
	for _, t := range turns {
		if searched == waitBatch || inRow == maxMisses {
			break
		}
		out, took, err := s.take(ctx, now, t)
		if err != nil {
			return err
		}
		if !took {
			continue
		}
		searched++
		switch out {
		case missed:
			inRow++
		case answered:
			inRow = 0
		}
	}
	return nil
}

// due says whether a folder is to be searched again. What waits
// for the owner is left alone: a sure release, a preview that can still be
// stored or is being made, a problem.
func (s *Service) due(f model.Found, now time.Time) (bool, error) {
	next := s.next(f)
	if next.IsZero() || now.Before(next) || s.computing(f.Folder) {
		return false, nil
	}
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil || !askable(state) {
		return false, err
	}
	planned, err := s.changes.Planned(f.Folder)
	return planned.ID == 0 || stale(f, planned), err
}

// next is when a folder is searched again by itself; zero for never. One
// without names comes again for its sound only.
func (s *Service) next(f model.Found) time.Time {
	unnamed := f.Problem == prepare.ErrNoNames.Error() && s.prep.Hears()
	if (f.Problem != "" && !unnamed) || isHit(f, s.rules.Sure) {
		return time.Time{}
	}
	if s.unheard(f) {
		return f.Searched.Add(prepare.UnheardAgain)
	}
	if !waits(f.Folder) || len(s.rules.Again) == 0 {
		return time.Time{}
	}
	wait := min(max(f.Tries, 1), len(s.rules.Again)) - 1
	return f.Searched.Add(s.rules.Again[wait])
}

// heardBefore are the releases an earlier search found by the sound of a
// folder and this one lacks.
func heardBefore(before model.Found, candidates []model.Candidate) []model.Candidate {
	return slices.DeleteFunc(slices.Clone(before.Candidates), func(old model.Candidate) bool {
		return !old.ByFingerprint || slices.ContainsFunc(candidates, func(c model.Candidate) bool { return c.ReleaseID == old.ReleaseID })
	})
}

// keepHeard adds to the candidates of a folder of so many tracks what an
// earlier search heard, for one that could not ask about the sound.
func keepHeard(f *model.Found, before model.Found, candidates []model.Candidate, tracks, sure int) []model.Candidate {
	// The wider search may now find what was heard: that stays confirmed.
	for i, c := range candidates {
		known := func(old model.Candidate) bool {
			return old.ReleaseID == c.ReleaseID && old.ByFingerprint && !old.Untold
		}
		if c.Wide && slices.ContainsFunc(before.Candidates, known) {
			candidates[i].Wide, candidates[i].ByFingerprint = false, true
		}
	}
	kept := heardBefore(before, candidates)
	if len(kept) > 0 {
		f.Problem = "" // only the names were missing
	}
	candidates = append(candidates, kept...)
	prepare.Rank(candidates, tracks, sure)
	prepare.Doubt(candidates, tracks, sure, func(c model.Candidate) bool {
		return slices.ContainsFunc(kept, func(k model.Candidate) bool { return k.ReleaseID == c.ReleaseID })
	})
	return candidates
}

// unheard says whether the sound of a folder is still to be asked about, and
// can be.
func (s *Service) unheard(f model.Found) bool {
	return f.Unheard && s.prep.Hears() && !prepare.IsBootleg(f.Folder)
}

// again is a search that is due. For the sound alone kept answers of
// MusicBrainz will do, and it is no further try.
func (s *Service) again(ctx context.Context, f model.Found, now time.Time) (outcome, error) {
	if s.unheard(f) {
		return s.searchAgain(ctx, f, now, f.Tries, prepare.AskKept)
	}
	return s.searchAgain(ctx, f, now, f.Tries+1, prepare.AskAnew)
}

// searchAgain searches a folder that holds what it held before and keeps
// the new releases. A failure of MusicBrainz is only logged and counts for
// no search.
func (s *Service) searchAgain(ctx context.Context, f model.Found, now time.Time, tries int, fresh prepare.Freshness) (outcome, error) {
	before := f
	taken, err := s.takenFrom(f.Folder)
	if err != nil {
		return notAsked, err
	}
	candidates, seen, err := s.look(ctx, f.Folder, fresh)
	out := answered
	switch {
	case ctx.Err() != nil:
		return notAsked, ctx.Err()
	case prepare.FolderFault(err):
		f.Problem, out = problemOf(err), notAsked
	case err != nil:
		slog.Warn("search inbox folder again", "folder", f.Folder, "err", err)
		s.miss(before, now, taken)
		return missed, nil
	default:
		f.Problem, f.Existing = "", ""
	}
	s.unmiss(f.Folder)
	if seen.Unheard {
		candidates = keepHeard(&f, before, candidates, seen.Sound.Tracks, s.rules.Sure)
	}
	// Reported first: a sure folder is not searched again, so a crash after
	// the search is stored would lose the hit.
	f.Candidates = candidates
	if err := s.report(f); err != nil {
		return out, err
	}
	return out, s.matches.SetSearch(before, model.Found{Searched: now, Tries: tries, Candidates: candidates, Problem: f.Problem, Existing: f.Existing, Unheard: seen.Unheard})
}

// OnHit has report told of each search that finds a release for an album that
// waits in prepare (W-03), see isHit; the same one may come again.
func (s *Service) OnHit(report func(model.Hit) error) { s.onHit = report }

func (s *Service) report(f model.Found) error {
	if s.onHit == nil || !waits(f.Folder) || f.Problem != "" || !isHit(f, s.rules.Sure) {
		return nil
	}
	best := f.Candidates[0]
	return s.onHit(model.Hit{Folder: f.Folder, ReleaseID: best.ReleaseID, Artist: best.Artist, Title: best.Title})
}

// AskSearches queues a new search of each folder in auto, preview and
// prepare (W-01). One from bootleg, one in the library already, or one that
// finds the queue full, is skipped and counted.
func (s *Service) AskSearches(folders []string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	return s.askEach(folders, s.askSearch)
}

func (s *Service) askSearch(folder string) error {
	if _, err := s.known(folder); err != nil {
		return err
	}
	if prepare.IsBootleg(folder) {
		return ErrNoRelease
	}
	_, state, err := s.changes.Tried(folder)
	if err != nil {
		return err
	}
	if !askable(state) {
		return ErrNoPlan
	}
	return s.enqueue(ask{kind: askSearch, folder: folder})
}

// searchLocked does the search the owner asked for. The beat of prepare
// counts only its own searches, so it does not slow down.
func (s *Service) searchLocked(ctx context.Context, f model.Found) error {
	_, state, err := s.changes.Tried(f.Folder)
	if err != nil || !askable(state) {
		return err
	}
	// After a problem, albums and damage are read anew: searched as a new
	// folder, but not while a pipe is there.
	if f.Problem != "" {
		gone, err := s.lookAgain(f)
		if err != nil || (Result{Found: gone}).Odd() != "" {
			return err
		}
		unit := model.Found{Folder: f.Folder, Changed: f.Changed, Files: f.Files, Bytes: f.Bytes}
		_, err = s.store(ctx, unit, gone, time.Now(), prepare.AskAnew)
		return err
	}
	_, err = s.searchAgain(ctx, f, time.Now(), max(f.Tries, 1), prepare.AskAnew) // searched now, also after a move
	return err
}

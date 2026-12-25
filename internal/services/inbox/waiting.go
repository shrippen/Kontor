package inbox

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

const (
	// waitLane is the inbox folder for albums MusicBrainz does not know
	// yet: they are searched again and again (E-04).
	waitLane = "prepare"
	// waitBatch is how many folders of prepare one pass searches. A search
	// takes some seconds, and auto must not wait for a hundred of them.
	waitBatch = 10
)

// errNoNames means MusicBrainz cannot be asked for the folder; the owner
// can still name a release.
var errNoNames = errors.New("the tags name no album or no artist")

// waits says whether an inbox folder lies in prepare.
func waits(folder string) bool { return strings.HasPrefix(folder, waitLane+"/") }

// searchWaiting searches the folders of prepare that are new, were written
// to or are due again, a few in each pass: new ones first, then the longest
// not tried. After a pass in which all failed, MusicBrainz is likely gone:
// one folder asks, until it answers.
func (s *Service) searchWaiting(ctx context.Context, now time.Time, current map[string]model.Found) error {
	s.forgetMisses(current)
	turns, err := s.turns(ctx, now, current)
	if err != nil {
		return err
	}
	batch := waitBatch
	if s.lost.Load() {
		batch = 1
	}
	turns = turns[:min(len(turns), batch)]

	failed := 0
	for _, t := range turns {
		if t.again {
			err = s.again(ctx, t.stored, now)
		} else {
			err = s.store(ctx, t.unit, t.stored, now)
		}
		if err != nil {
			return err
		}
		if _, ok := s.lastMiss(t.unit); ok {
			failed++
		}
	}
	switch {
	case failed == waitBatch:
		s.lost.Store(true)
	case failed < len(turns):
		s.lost.Store(false)
	}
	return nil
}

// turn is a folder of prepare that is to be searched.
type turn struct {
	unit, stored model.Found
	again        bool      // it holds what it held at its last search
	last         time.Time // when it was last tried; zero: never
}

// turns are the folders to be searched now, the next one first.
func (s *Service) turns(ctx context.Context, now time.Time, current map[string]model.Found) ([]turn, error) {
	stored, err := s.matches.All()
	if err != nil {
		return nil, err
	}
	var out []turn
	for _, folder := range slices.Sorted(maps.Keys(current)) {
		unit, f := current[folder], stored[folder]
		if !waits(folder) || now.Sub(unit.Changed) < s.rules.Quiet {
			continue
		}
		t := turn{unit: unit, stored: f, again: same(f, unit) && f.Tries != unsearched}
		if t.again {
			if err := s.complete(ctx, f); err != nil {
				return nil, err
			}
			if due, err := s.due(f, now); err != nil {
				return nil, err
			} else if !due {
				continue
			}
			t.last = f.Searched
		}
		if m, ok := s.lastMiss(unit); ok {
			if now.Before(m.retry()) {
				continue
			}
			t.last = m.at
		}
		out = append(out, t)
	}
	slices.SortStableFunc(out, func(a, b turn) int { return a.last.Compare(b.last) })
	return out, nil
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
	unnamed := f.Problem == errNoNames.Error() && s.hears()
	if (f.Problem != "" && !unnamed) || isSure(f, s.rules.Sure) {
		return time.Time{}
	}
	if s.unheard(f) {
		return f.Searched.Add(unheardAgain)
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
func keepHeard(f *model.Found, before model.Found, candidates []model.Candidate, tracks int) []model.Candidate {
	kept := heardBefore(before, candidates)
	if len(kept) == 0 {
		return candidates
	}
	candidates = append(candidates, kept...)
	rank(candidates, tracks)
	f.Problem = "" // only the names were missing
	return candidates
}

// unheard says whether the sound of a folder is still to be asked about, and
// can be.
func (s *Service) unheard(f model.Found) bool {
	return f.Unheard && s.hears() && !isBootleg(f.Folder)
}

// again is a search that is due. For the sound alone kept answers of
// MusicBrainz will do, and it is no further try.
func (s *Service) again(ctx context.Context, f model.Found, now time.Time) error {
	if s.unheard(f) {
		return s.searchAgain(ctx, f, now, f.Tries, askKept)
	}
	return s.searchAgain(ctx, f, now, f.Tries+1, askAnew)
}

// searchAgain searches a folder that holds what it held before and keeps
// the new releases. A failure of MusicBrainz is only logged and counts for
// no search.
func (s *Service) searchAgain(ctx context.Context, f model.Found, now time.Time, tries int, fresh freshness) error {
	before := f
	candidates, seen, err := s.look(ctx, f.Folder, fresh)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, new(*folderError)):
		f.Problem = err.Error()
	case err != nil:
		slog.Warn("search inbox folder again", "folder", f.Folder, "err", err)
		s.missed(before, now)
		return nil
	default:
		f.Problem, f.Existing = "", ""
	}
	s.found(f.Folder)
	if seen.unheard {
		candidates = keepHeard(&f, before, candidates, seen.sound.Tracks)
	}
	// Reported first: a sure folder is not searched again, so a crash after
	// the search is stored would lose the hit.
	f.Candidates = candidates
	if err := s.report(f); err != nil {
		return err
	}
	return s.matches.SetSearch(before, model.Found{Searched: now, Tries: tries, Candidates: candidates, Problem: f.Problem, Existing: f.Existing, Unheard: seen.unheard})
}

// OnHit has report told of each search that finds a sure release for an
// album that waits in prepare (W-03); the same one may come again.
func (s *Service) OnHit(report func(model.Hit) error) { s.onHit = report }

func (s *Service) report(f model.Found) error {
	if s.onHit == nil || !waits(f.Folder) || f.Problem != "" || !isSure(f, s.rules.Sure) {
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
	return askEach(folders, s.askSearch)
}

func (s *Service) askSearch(folder string) error {
	if _, err := s.known(folder); err != nil {
		return err
	}
	if isBootleg(folder) {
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
	return s.searchAgain(ctx, f, time.Now(), max(f.Tries, 1), askAnew) // searched now, also after a move
}

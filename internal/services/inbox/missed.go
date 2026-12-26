package inbox

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/prepare"
)

// maxMisses is how many searches in a row may fail before a pass ends:
// MusicBrainz is likely gone then.
const maxMisses = 3

// outcome is what came of a search.
type outcome int

const (
	notAsked outcome = iota // the folder itself fails: MusicBrainz was not asked
	answered
	missed // MusicBrainz failed
)

// misses are the folders of prepare whose last search failed on MusicBrainz.
// Kept in memory only: after a restart they count as new.
type misses struct {
	mu sync.Mutex
	by map[string]miss
}

type miss struct {
	unit  model.Found // what the folder held then
	at    time.Time
	taken int // changes that had taken files out of it before the search
}

func (s *Service) miss(unit model.Found, now time.Time, taken int) {
	if !waits(unit.Folder) {
		return
	}
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	if s.misses.by == nil {
		s.misses.by = map[string]miss{}
	}
	s.misses.by[unit.Folder] = miss{unit, now, taken}
}

// standing are the failures of these folders that still count: of one whose
// files a change took since, the folder that failed is no longer there, though
// no pass may have seen that yet.
func (s *Service) standing(folders []string) (map[string]miss, error) {
	out := map[string]miss{}
	for _, folder := range folders {
		if m, ok := s.lastMiss(folder); ok {
			out[folder] = m
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	taken, err := s.changes.Taken(slices.Collect(maps.Keys(out)))
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(out, func(folder string, m miss) bool { return taken[folder] != m.taken })
	return out, nil
}

// takenFrom is how many changes took files out of a folder; asked before a
// search, so that one made while it runs counts.
func (s *Service) takenFrom(folder string) (int, error) {
	taken, err := s.changes.Taken([]string{folder})
	return taken[folder], err
}

// unmiss forgets the failure of a folder: searched or gone.
func (s *Service) unmiss(folder string) {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()
	delete(s.misses.by, folder)
}

func (s *Service) lastMiss(folder string) (miss, bool) {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	m, ok := s.misses.by[folder]
	return m, ok
}

// missedFolders are the folders with a failure, by name.
func (s *Service) missedFolders() []string {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	var out []string
	for folder := range s.misses.by {
		out = append(out, folder)
	}
	slices.Sort(out)
	return out
}

// turn is a folder of prepare that may be searched.
type turn struct {
	unit, stored model.Found
	again        bool      // it holds what it held at its last search
	last         time.Time // when it was last tried; zero: never
}

// turns are the folders of prepare in the order they are searched: new ones
// first, then the longest not tried.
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
			t.last = f.Searched
		}
		// Written to since the failure: like a new one.
		if m, ok := s.lastMiss(folder); ok && same(m.unit, unit) {
			t.last = m.at
		}
		out = append(out, t)
	}
	slices.SortStableFunc(out, func(a, b turn) int { return a.last.Compare(b.last) })
	return out, nil
}

// take searches the folder of a turn, if it is due right now: a preview made
// during the pass holds it back.
func (s *Service) take(ctx context.Context, now time.Time, t turn) (outcome, bool, error) {
	if !t.again {
		out, err := s.store(ctx, t.unit, t.stored, now, prepare.AskKept)
		return out, true, err
	}
	due, err := s.due(t.stored, now)
	if err != nil || !due {
		return notAsked, false, err
	}
	out, err := s.again(ctx, t.stored, now)
	return out, true, err
}

// sayMiss marks the row of a folder whose search failed, if it is searched
// again by itself. Its date stays only while it lies ahead: after a search by
// hand the next one by itself may be days away.
func (s *Service) sayMiss(r *Result) error {
	standing, err := s.standing([]string{r.Folder})
	m, ok := standing[r.Folder]
	if !ok {
		return err
	}
	// Written to since, or moved here: searched like a new one.
	if !same(m.unit, r.Found) || r.Tries == unsearched {
		r.Failed, r.Next = true, time.Time{}
		return nil
	}
	// Due when its time comes: no preview, problem or sure release holds it.
	due, err := s.due(r.Found, s.next(r.Found))
	r.Failed = due
	if !r.Next.After(time.Now()) {
		r.Next = time.Time{}
	}
	return err
}

// Unlisted are the folders of prepare that have none of these rows, as their
// search fails.
func (s *Service) Unlisted(rows []Result) ([]string, error) {
	listed := map[string]bool{}
	for _, r := range rows {
		listed[r.Folder] = true
	}
	folders := slices.DeleteFunc(s.missedFolders(), func(folder string) bool { return listed[folder] })
	standing, err := s.standing(folders)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(folders, func(folder string) bool {
		_, ok := standing[folder]
		return !ok
	}), nil
}

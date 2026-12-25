package inbox

import (
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/files/watch"
	"kontor/internal/model"
)

// longestMissWait is the most a folder waits after searches that failed.
const longestMissWait = 6 * time.Hour

// misses are the folders whose last search failed on MusicBrainz. Kept in
// memory only: after a restart each is tried again right away.
type misses struct {
	mu sync.Mutex
	by map[string]miss
}

type miss struct {
	unit model.Found // what the folder held then
	at   time.Time
	n    int // failures in a row
}

// retry is when the folder is due again: right away after the first
// failure, then after 10, 20, 40 … minutes.
func (m miss) retry() time.Time {
	if m.n < 2 {
		return m.at
	}
	wait := watch.Every
	for i := 2; i < m.n && wait < longestMissWait; i++ {
		wait *= 2
	}
	return m.at.Add(min(wait, longestMissWait))
}

func (s *Service) missed(unit model.Found, now time.Time) {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	if s.misses.by == nil {
		s.misses.by = map[string]miss{}
	}
	s.misses.by[unit.Folder] = miss{unit: unit, at: now, n: s.misses.by[unit.Folder].n + 1}
}

func (s *Service) found(folder string) {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()
	delete(s.misses.by, folder)
}

// lastMiss is the failure of the folder as it is now; one written to since
// counts as new.
func (s *Service) lastMiss(unit model.Found) (miss, bool) {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	m, ok := s.misses.by[unit.Folder]
	return m, ok && same(m.unit, unit)
}

// forgetMisses drops the folders that are gone.
func (s *Service) forgetMisses(current map[string]model.Found) {
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	for folder := range s.misses.by {
		if _, ok := current[folder]; !ok {
			delete(s.misses.by, folder)
		}
	}
}

// sayMiss gives the row of a folder whose search failed the time it goes
// on, if it is searched again by itself.
func (s *Service) sayMiss(r *Result) {
	s.misses.mu.Lock()
	m, ok := s.misses.by[r.Folder]
	s.misses.mu.Unlock()
	if !ok || !waits(r.Folder) {
		return
	}

	next := m.retry()
	if same(m.unit, r.Found) { // else written to: searched like a new one
		due := s.next(r.Found)
		if due.IsZero() || !askable(r.Import) {
			return
		}
		if due.After(next) {
			next = due
		}
	}
	r.Failed, r.Next = true, next
}

// Unlisted is a folder of prepare that was never searched, as that fails.
type Unlisted struct {
	Folder string
	Next   time.Time // from when it is tried again
}

// Unlisted are the failing folders that have none of these rows.
func (s *Service) Unlisted(rows []Result) []Unlisted {
	listed := map[string]bool{}
	for _, r := range rows {
		listed[r.Folder] = true
	}
	s.misses.mu.Lock()
	defer s.misses.mu.Unlock()

	var out []Unlisted
	for folder, m := range s.misses.by {
		if waits(folder) && !listed[folder] {
			out = append(out, Unlisted{folder, m.retry()})
		}
	}
	slices.SortFunc(out, func(a, b Unlisted) int { return strings.Compare(a.Folder, b.Folder) })
	return out
}

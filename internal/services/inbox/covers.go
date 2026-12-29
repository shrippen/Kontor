package inbox

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
)

// Cover is the small picture of an inbox folder; empty if it has none.
func (s *Service) Cover(folder string) ([]byte, error) {
	return s.matches.Cover(folder)
}

// CoverOf names the small picture of an inbox folder: the colour it has most,
// "" if it has none, and its sum.
func (s *Service) CoverOf(folder string) (color, sum string, err error) {
	return s.matches.CoverOf(folder)
}

// PlannedCover is the picture a preview writes as cover, nil if none.
func (s *Service) PlannedCover(id int64) ([]byte, error) { return s.changes.Cover(id) }

// A cover that could not be read is tried again after coverWait, doubling
// up to coverWaitMost.
const (
	coverWait     = 10 * time.Minute
	coverWaitMost = 24 * time.Hour
)

// misread are the folders whose cover could not be read. In memory only:
// after a restart they are tried at once, as nothing or only a stand-in is
// kept of them.
type misread struct {
	mu sync.Mutex
	by map[string]attempt
}

type attempt struct {
	unit  model.Found // what the folder held then
	next  time.Time
	tries int
}

// keepCovers reads the cover of each folder that is quiet and new or changed
// since it was read, and forgets those of folders that are gone (#184).
func (s *Service) keepCovers(ctx context.Context, now time.Time, current map[string]model.Found, shut model.Shut) error {
	kept, err := s.matches.Covers()
	if err != nil {
		return err
	}

	for _, folder := range slices.Sorted(maps.Keys(current)) {
		unit := current[folder]
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A copy still running would give half a picture (E-06).
		if now.Sub(unit.Changed) < s.rules.Quiet {
			continue
		}
		before, ok := kept[folder]
		if !s.coverDue(unit, now, ok && before.Kind == repos.CoverRead && same(before.Unit, unit)) {
			continue
		}
		cover, err := s.prep.CoverAmong(folder)
		s.tried(unit, now, err)
		// Nothing is kept of what was not read: that is not "no picture".
		if err != nil && cover.Thumb == nil {
			continue
		}
		kind := repos.CoverRead
		if err != nil {
			kind = repos.CoverStandIn
		}
		if err := s.matches.SetCover(unit, cover, kind); err != nil {
			return err
		}
	}
	return s.matches.DropCovers(goneFrom(kept, current, shut))
}

// coverDue says whether the cover of a folder is to be read: not yet kept
// for what it holds, or its wait after a failure is over.
func (s *Service) coverDue(unit model.Found, now time.Time, kept bool) bool {
	s.misread.mu.Lock()
	defer s.misread.mu.Unlock()

	if failed, ok := s.misread.by[unit.Folder]; ok && same(failed.unit, unit) {
		return !now.Before(failed.next)
	}
	return !kept
}

// tried notes how reading the cover of a folder went; a failure is said once
// for what the folder holds.
func (s *Service) tried(unit model.Found, now time.Time, err error) {
	s.misread.mu.Lock()
	defer s.misread.mu.Unlock()

	if err == nil {
		delete(s.misread.by, unit.Folder)
		return
	}
	failed, ok := s.misread.by[unit.Folder]
	if !ok || !same(failed.unit, unit) {
		slog.Warn("cover of an inbox folder", "folder", unit.Folder, "err", err)
		failed = attempt{unit: unit}
	}
	wait := min(coverWait<<failed.tries, coverWaitMost)
	failed.next = now.Add(wait)
	if wait < coverWaitMost {
		failed.tries++
	}
	if s.misread.by == nil {
		s.misread.by = map[string]attempt{}
	}
	s.misread.by[unit.Folder] = failed
}

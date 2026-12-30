package inbox

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// shutProblem begins the problem of a folder nobody may look into; its path follows.
const shutProblem = "no right to look into "

// Shut is the folder in it nobody may look into, or "".
func (r Result) Shut() string {
	folder, ok := strings.CutPrefix(r.Problem, shutProblem)
	if !ok {
		return ""
	}
	return folder
}

// seeing is holding with the folders of music in it nobody may look into. An album
// that has one is not in current, so it is neither searched nor moved nor imported.
func (s *Service) seeing(ctx context.Context) (current map[string]model.Found, shut model.Shut, err error) {
	// The empty mount point of a disk that is not there: nothing is gone. Asked
	// before and after the list, as the disk may come or go while it is made.
	if err := s.inboxThere(); err != nil {
		return nil, nil, err
	}
	albums, bare, err := scan.List(ctx, s.folders, model.RootInbox)
	shut, err = scan.Open(err)
	if err != nil {
		return nil, nil, err
	}
	if err := s.inboxThere(); err != nil {
		return nil, nil, err
	}
	shut = slices.DeleteFunc(shut, s.rules.ForBooks)
	set := shut.Set()
	current = units(s.rules.Music(albums), s.rules.Music(bare))
	maps.DeleteFunc(current, func(folder string, _ model.Found) bool { return set.Touches(folder) })
	return current, shut, nil
}

// inboxThere makes sure the inbox is the known one; that it is not is said of the
// inbox, of no album, whoever asked.
func (s *Service) inboxThere() error {
	err := s.changes.PresentInbox()
	if err != nil {
		s.stall(unreadable(err))
	}
	return err
}

// Shut are whole lanes nobody may look into, as the last pass found them: what lies
// there is not in the list, or as it was.
func (s *Service) Shut() model.Shut {
	if lanes := s.lanes.Load(); lanes != nil {
		return *lanes
	}
	return nil
}

func (s *Service) keepLanes(shut model.Shut) {
	lanes := slices.DeleteFunc(slices.Clone(shut), func(folder string) bool { return !slices.Contains(listed, folder) })
	if len(lanes) == 0 {
		s.lanes.Store(nil)
		return
	}
	slog.Warn("folders of the inbox cannot be read", "folders", lanes)
	s.lanes.Store(&lanes)
}

// keepShut stores the albums with a shut folder, with that as their problem. Without
// the time of its last write each is searched anew once it can be read.
func (s *Service) keepShut(shut model.Shut, stored map[string]model.Found, now time.Time) error {
	for _, folder := range shut {
		name, ok := unitOf(folder)
		if !ok || slices.Contains(shut, Result{Found: stored[name]}.Shut()) {
			continue
		}
		f := stored[name]
		f.Folder, f.Problem, f.Existing, f.Changed = name, shutProblem+folder, "", time.Unix(0, 0)
		if f.Searched.IsZero() {
			f.Searched = now
		}
		if err := s.matches.Set(f); err != nil {
			return err
		}
		stored[name] = f
	}
	return nil
}

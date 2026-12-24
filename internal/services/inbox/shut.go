package inbox

import (
	"context"
	"fmt"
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
	albums, bare, err := scan.List(ctx, s.folders, model.RootInbox)
	shut, err = scan.Open(err)
	if err != nil {
		return nil, nil, err
	}
	shut = slices.DeleteFunc(shut, s.rules.forBooks)
	for _, folder := range shut {
		if slices.Contains(listed, folder) { // no album, and with it all of them
			return nil, nil, fmt.Errorf("%s%s", shutProblem, folder)
		}
	}
	current = units(s.rules.music(albums), s.rules.music(bare))
	maps.DeleteFunc(current, func(folder string, _ model.Found) bool { return shut.Touches(folder) })
	return current, shut, nil
}

// keepShut stores the albums with a shut folder, with that as their problem. Without
// the time of its last write each is searched anew once it can be read.
func (s *Service) keepShut(shut model.Shut, stored map[string]model.Found, now time.Time) error {
	for _, folder := range shut {
		name, ok := unitOf(folder)
		if !ok || strings.HasPrefix(stored[name].Problem, shutProblem) && shut.Holds(strings.TrimPrefix(stored[name].Problem, shutProblem)) {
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

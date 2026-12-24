package library

import (
	"log/slog"

	"kontor/internal/checks"
	"kontor/internal/model"
)

// Shut are the folders the last scan had no right to look into, by path. The
// catalogue still has what it knew of them.
func (s *Service) Shut() (model.Shut, error) { return s.albums.Shut() }

// keepShut stores them before the scan stores or drops anything.
func (s *Service) keepShut(shut model.Shut) error {
	if shut != nil {
		slog.Warn("folders of the library cannot be read", "folders", shut)
	}
	return s.albums.SetShut(shut)
}

// known is what a shut folder leaves of an album and of where it belongs: no track is
// missing that may lie there, and no folder moves with one in it, or to one.
func known(c model.Card, want model.Wanted, shut model.ShutSet, others checks.Discs) (model.Card, model.Wanted) {
	if c.Tracks < c.Expected && others.May(c.Folder) {
		c.Expected = 0
	}
	if !want.NoPath && want.Path != "" && (shut.Touches(c.Folder) || shut.Touches(want.Path)) {
		want = model.Wanted{}
	}
	return c, want
}

// unseen parts what the catalogue has and the scan did not find: kept lies in a shut
// folder and stays as it is, the rest is gone.
func unseen(before, now map[string][]model.File, shut model.Shut) (kept map[string][]model.File, gone []string) {
	set := shut.Set()
	kept = map[string][]model.File{}
	for folder, list := range before {
		if _, ok := now[folder]; ok {
			continue
		}
		if set.Holds(folder) {
			kept[folder] = list
			continue
		}
		gone = append(gone, folder)
	}
	return kept, gone
}

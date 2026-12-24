package library

import (
	"log/slog"
	"path"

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

// partOf is an album of which no track counts as missing if a folder beside its own
// is shut: that may be its other disc.
func partOf(c model.Card, shut model.Shut) model.Card {
	if above := path.Dir(c.Folder); above != top && shut.Touches(above) {
		c.Expected = 0
	}
	return c
}

// unseen parts what the catalogue has and the scan did not find: kept lies in a shut
// folder and stays as it is, the rest is gone.
func unseen(before, now map[string][]model.File, shut model.Shut) (kept map[string][]model.File, gone []string) {
	kept = map[string][]model.File{}
	for folder, list := range before {
		if _, ok := now[folder]; ok {
			continue
		}
		if shut.Holds(folder) {
			kept[folder] = list
			continue
		}
		gone = append(gone, folder)
	}
	return kept, gone
}

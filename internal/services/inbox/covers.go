package inbox

import (
	"context"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// Cover is the small picture of an inbox folder; empty if it has none.
func (s *Service) Cover(folder string) ([]byte, error) {
	return s.matches.Cover(folder)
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
		if before, ok := kept[folder]; ok && same(before.Unit, unit) {
			continue
		}
		if err := s.matches.SetCover(unit, s.coverAmong(folder)); err != nil {
			return err
		}
	}

	return s.matches.DropCovers(goneFrom(kept, current, shut))
}

// coverAmong is the small copy of the picture an import of the folder would
// take as its cover: a file that comes along (bestCover), else one of a
// track. What cannot be read or shown is passed by; none gives the zero Cover.
func (s *Service) coverAmong(folder string) model.Cover {
	// A track that cannot be read leaves the others, so only warn.
	found, err := scan.Folder(s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		slog.Warn("cover of an inbox folder", "folder", folder, "err", err)
	}

	dirs := map[string]bool{".": true}
	var pictured []model.Place
	for _, track := range found.Tracks {
		name, err := filepath.Rel(filepath.FromSlash(folder), filepath.FromSlash(track.Place.Rel))
		if err != nil {
			continue
		}
		dirs[path.Dir(filepath.ToSlash(name))] = true
		if track.Pictures > 0 {
			pictured = append(pictured, track.Place)
		}
	}

	others := slices.Clone(found.Others)
	for {
		file, ok := bestCover(others, dirs)
		if !ok {
			break
		}
		if cover := s.small(model.Place{Root: model.RootInbox, Rel: path.Join(folder, filepath.ToSlash(file.Name))}); cover.Thumb != nil {
			return cover
		}
		others = slices.DeleteFunc(others, func(other model.File) bool { return other.Name == file.Name })
	}

	// Only the first track with a picture, as the library does: a folder of
	// broken ones is not read through.
	if len(pictured) == 0 {
		return model.Cover{}
	}
	return s.small(pictured[0])
}

// small reads the picture at place; the zero Cover if it cannot be shown.
func (s *Service) small(place model.Place) model.Cover {
	cover, err := scan.SmallCover(s.folders, place)
	if err != nil {
		slog.Warn("cover of an inbox folder", "file", place.Rel, "err", err)
	}
	return cover
}

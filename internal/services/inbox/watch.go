package inbox

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
)

// quiet is how long nothing may have been written to a folder before it
// is searched (E-06): a copy still running would give a wrong match.
const quiet = 60 * time.Second

// searched are the inbox folders whose albums are looked up on their own:
// bootleg never is (E-03), prepare later on a slower beat (E-04).
var searched = []string{"auto", "preview"}

// Refresh searches each album folder in auto and preview that is new or
// written to since its last search, once it has been quiet, and stores
// up to five releases; folders gone from the inbox are forgotten. now
// is the time to measure quiet against.
func (s *Service) Refresh(ctx context.Context, now time.Time) error {
	albums, bare, err := scan.List(ctx, s.folders, model.RootInbox)
	if err != nil {
		return err
	}
	newest := units(albums, bare)
	stored, err := s.matches.All()
	if err != nil {
		return err
	}

	for _, folder := range slices.Sorted(maps.Keys(newest)) {
		changed := newest[folder]
		if now.Sub(changed) < quiet || stored[folder].Changed.Equal(changed) {
			continue
		}
		if err := s.store(ctx, folder, changed, now); err != nil {
			return err
		}
	}

	var gone []string
	for folder := range stored {
		if _, ok := newest[folder]; !ok {
			gone = append(gone, folder)
		}
	}
	return s.matches.Drop(gone)
}

// store searches one folder and keeps what it found. A folder without
// audio keeps that reason. Any other failure, mostly MusicBrainz busy or
// gone, is logged and not stored, so the next run tries again.
func (s *Service) store(ctx context.Context, folder string, changed, now time.Time) error {
	found := model.Found{Folder: folder, Changed: changed, Searched: now}
	candidates, err := s.Search(ctx, folder)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errEmpty):
		found.Problem = err.Error()
	case err != nil:
		slog.Warn("search inbox folder", "folder", folder, "err", err)
		return nil
	}
	found.Candidates = candidates
	return s.matches.Set(found)
}

// units gives each album folder below auto and preview the time its
// newest file was written: "auto/Ann - Fog/CD2/01.flac" counts for
// "auto/Ann - Fog". bare counts too: a cover still being copied.
func units(albums, bare map[string][]model.File) map[string]time.Time {
	out := map[string]time.Time{}
	for _, list := range []map[string][]model.File{albums, bare} {
		for folder, files := range list {
			unit, ok := unitOf(folder)
			if !ok {
				continue
			}
			for _, f := range files {
				if f.Changed.After(out[unit]) {
					out[unit] = f.Changed
				}
			}
		}
	}

	// A folder that only holds no music is no album to search.
	for unit := range out {
		if !holdsAudio(unit, albums) {
			delete(out, unit)
		}
	}
	return out
}

func unitOf(folder string) (string, bool) {
	parts := strings.SplitN(folder, "/", 3)
	if len(parts) < 2 || !slices.Contains(searched, parts[0]) {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}

func holdsAudio(unit string, albums map[string][]model.File) bool {
	for folder := range albums {
		if folder == unit || strings.HasPrefix(folder, unit+"/") {
			return true
		}
	}
	return false
}

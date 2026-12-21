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
	"kontor/internal/files/watch"
	"kontor/internal/model"
)

// Quiet is how long nothing may have been written to a folder before it
// is searched (E-06): a copy still running would give a wrong match.
const Quiet = 60 * time.Second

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
	current := units(albums, bare)
	stored, err := s.matches.All()
	if err != nil {
		return err
	}

	for _, folder := range slices.Sorted(maps.Keys(current)) {
		unit := current[folder]
		if now.Sub(unit.Changed) < Quiet || same(stored[folder], unit) {
			continue
		}
		if err := s.store(ctx, unit, now); err != nil {
			return err
		}
	}

	var gone []string
	for folder := range stored {
		if _, ok := current[folder]; !ok {
			gone = append(gone, folder)
		}
	}
	return s.matches.Drop(gone)
}

// Changes signals each write below auto and preview, so Refresh can run
// once the folder is quiet instead of on a fixed beat.
func (s *Service) Changes(ctx context.Context) (<-chan struct{}, error) {
	var roots []string
	for _, lane := range searched {
		root, err := s.folders.Abs(model.Place{Root: model.RootInbox, Rel: lane})
		if err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	return watch.Changes(ctx, roots)
}

// same says whether a folder holds what it held at its last search: no
// write since, and as many files of the same size (a file deleted).
func same(last, now model.Found) bool {
	return last.Changed.Equal(now.Changed) && last.Files == now.Files && last.Bytes == now.Bytes
}

// store searches one folder and keeps what it found, or why the folder
// cannot be searched, until the folder changes. A failure of MusicBrainz
// (busy, gone, refusing) is only logged, so the next run tries again.
func (s *Service) store(ctx context.Context, found model.Found, now time.Time) error {
	found.Searched = now
	candidates, err := s.Search(ctx, found.Folder)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, new(*folderError)):
		found.Problem = err.Error() // e.g. no audio files, a file not readable
	case err != nil:
		slog.Warn("search inbox folder", "folder", found.Folder, "err", err)
		return nil
	}
	found.Candidates = candidates
	return s.matches.Set(found)
}

// units gives each album folder below auto and preview what it holds:
// "auto/Ann - Fog/CD2/01.flac" counts for "auto/Ann - Fog". bare counts
// too: a cover still being copied.
func units(albums, bare map[string][]model.File) map[string]model.Found {
	out := map[string]model.Found{}
	for _, list := range []map[string][]model.File{albums, bare} {
		for folder, files := range list {
			name, ok := unitOf(folder)
			if !ok {
				continue
			}
			unit := out[name]
			unit.Folder = name
			for _, f := range files {
				unit.Changed = latest(unit.Changed, f.Touched)
				unit.Files++
				unit.Bytes += f.Size
			}
			out[name] = unit
		}
	}

	// A folder that only holds no music is no album to search.
	for name := range out {
		if !holdsAudio(name, albums) {
			delete(out, name)
		}
	}
	return out
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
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

package inbox

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/files/watch"
	"kontor/internal/model"
)

const (
	// margin is what Watch waits longer than Rules.Quiet after the last
	// write, so the folder counts as quiet.
	margin = 5 * time.Second
	// every looks anyway, for writes inotify does not see (another
	// machine writing into a network mount).
	every = 10 * time.Minute
)

// searched are the inbox folders whose albums are looked up on their own;
// those in prepare on a slower beat (waiting.go).
var searched = []string{autoLane, previewLane}

// listed are the inbox folders whose albums the inbox page shows: bootleg
// is never searched, its albums keep their own tags (E-03).
var listed = append(slices.Clone(searched), waitLane, bootlegLane)

// Pass searches each album folder in auto and preview that is new or
// written to since its last search, once it has been quiet, and stores
// up to five releases, five more its source names and, with none of them sure,
// five its sound tells; one in bootleg it stores unsearched. Folders gone
// from the inbox are forgotten. In
// mode AlsoImport it then imports what is sure in auto. Last come a few
// folders of prepare. now is the time to measure quiet against.
func (s *Service) Pass(ctx context.Context, now time.Time, mode Mode) error {
	current, err := s.refresh(ctx, now)
	if err != nil {
		return err
	}
	if mode == AlsoImport {
		if err := s.importSure(ctx, now, current); err != nil {
			return err
		}
	}
	return s.searchWaiting(ctx, now, current)
}

// refresh does the search, except in prepare, and returns what each folder holds now.
func (s *Service) refresh(ctx context.Context, now time.Time) (map[string]model.Found, error) {
	current, err := s.holding(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := s.matches.All()
	if err != nil {
		return nil, err
	}

	left := waitBatch
	for _, folder := range slices.Sorted(maps.Keys(current)) {
		unit := current[folder]
		if waits(folder) || now.Sub(unit.Changed) < s.rules.Quiet {
			continue
		}
		if same(stored[folder], unit) && stored[folder].Tries != unsearched {
			if err := s.complete(ctx, stored[folder]); err != nil {
				return nil, err
			}
			if left, err = s.hearAgain(ctx, stored[folder], now, left); err != nil {
				return nil, err
			}
			continue
		}
		if err := s.store(ctx, unit, stored[folder], now); err != nil {
			return nil, err
		}
	}

	var gone []string
	for folder := range stored {
		if _, ok := current[folder]; !ok {
			gone = append(gone, folder)
		}
	}
	return current, s.matches.Drop(gone)
}

// hearAgain searches a folder again whose sound could not be asked about,
// while a pass has some left, and returns how many are.
func (s *Service) hearAgain(ctx context.Context, f model.Found, now time.Time, left int) (int, error) {
	if left == 0 {
		return left, nil
	}
	due, err := s.due(f, now)
	if err != nil || !due {
		return left, err
	}
	return left - 1, s.again(ctx, f, now)
}

// complete adds to a stored search what was not kept when it was made.
func (s *Service) complete(ctx context.Context, f model.Found) error {
	if err := s.keepAlbums(f); err != nil {
		return err
	}
	return s.keepDamaged(ctx, f)
}

// keepAlbums gives a stored search that lacks them (made before they were
// kept, E-12) the albums its files belong to, or the files of each; the
// search stays as it was.
func (s *Service) keepAlbums(f model.Found) error {
	lacksFiles := mixed(f) && f.Albums[0].Files == ""
	if (f.Albums != nil && !lacksFiles) || isBootleg(f.Folder) {
		return nil
	}
	albums, err := s.albumsOf(f.Folder)
	if err != nil {
		slog.Warn("tell the albums of an inbox folder", "folder", f.Folder, "err", err)
		return nil
	}
	if lacksFiles {
		return s.matches.SetFiles(f.Folder, albums)
	}
	return s.matches.SetAlbums(f.Folder, albums)
}

// keepDamaged checks the files of a stored search that was made before
// they were checked, or whose check failed (E-13).
func (s *Service) keepDamaged(ctx context.Context, f model.Found) error {
	if f.Damaged != nil {
		return nil
	}
	damaged := s.damaged(ctx, f.Folder)
	if damaged == nil {
		return ctx.Err()
	}
	return s.matches.SetDamaged(f.Folder, damaged)
}

// damaged lists the files of an inbox folder that are not whole; nil if
// they could not be read.
func (s *Service) damaged(ctx context.Context, folder string) []model.Damaged {
	out, err := scan.Damaged(ctx, s.folders, model.Place{Root: model.RootInbox, Rel: folder})
	if err != nil {
		slog.Warn("check the files of an inbox folder", "folder", folder, "err", err)
		return nil
	}
	return out
}

// holding scans the inbox and returns what each folder of music holds now.
func (s *Service) holding(ctx context.Context) (map[string]model.Found, error) {
	albums, bare, err := scan.List(ctx, s.folders, model.RootInbox)
	if err != nil {
		return nil, err
	}
	return units(s.rules.music(albums), s.rules.music(bare)), nil
}

// Mode says whether Watch also imports.
type Mode int

const (
	// OnlySearch searches and imports nothing, as while the read-only
	// switch is on: an import would fail and wait for the owner.
	OnlySearch Mode = iota
	// AlsoImport imports what is sure in auto after each search (E-01).
	AlsoImport
)

// Watch searches new albums in auto and preview, and lists those in
// bootleg, until ctx ends: at
// start, once the folders are quiet after the last write, and every so often; in mode
// AlsoImport it then imports what is sure in auto. What the owner asks for
// waits in the queue, which is served apart.
func (s *Service) Watch(ctx context.Context, mode Mode) {
	changes, err := s.writes(ctx)
	if err != nil {
		slog.Warn("watch the inbox; looking every "+every.String()+" only", "err", err)
	}
	pace(ctx, changes, s.rules.Quiet+margin, every, func() {
		if err := s.Pass(ctx, time.Now(), mode); err != nil && ctx.Err() == nil {
			slog.Error("search the inbox", "err", err)
		}
	})
}

// pace runs work at once, wait after the last of a burst of changes, and
// on each beat, until ctx ends. A beat does not move a wait that runs. A
// nil changes only paces by the beat.
func pace(ctx context.Context, changes <-chan struct{}, wait, beat time.Duration, work func()) {
	work()
	due := time.NewTimer(wait)
	due.Stop()
	defer due.Stop()
	tick := time.NewTicker(beat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			due.Reset(wait)
		case <-tick.C:
			work()
		case <-due.C:
			work()
		}
	}
}

// writes signals each write below auto and preview; bootleg is listed
// on the beat only (owner, E-06).
func (s *Service) writes(ctx context.Context) (<-chan struct{}, error) {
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
	if last.BeforeM4B && now.HasM4B && last.Problem != leftProblem {
		return false
	}
	return last.Changed.Equal(now.Changed) && last.Files == now.Files && last.Bytes == now.Bytes
}

// store searches one folder and keeps what it found, or why the folder
// cannot be searched, until the folder changes. A failure of MusicBrainz
// (busy, gone, refusing) is only logged, so the next run tries again.
// before is the stored row: one that was moved here keeps what was heard.
func (s *Service) store(ctx context.Context, found, before model.Found, now time.Time) error {
	found.Searched, found.Tries = now, 1
	if isBootleg(found.Folder) {
		return s.keepFound(ctx, found) // listed, never searched
	}
	candidates, seen, err := s.look(ctx, found.Folder, askKept)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, new(*folderError)):
		found.Problem = err.Error() // e.g. no audio files, a file not readable
		if seen.albums == nil {
			seen.albums = []model.Group{} // known: none, so no pass reads it again for them
		}
	case err != nil:
		slog.Warn("search inbox folder", "folder", found.Folder, "err", err)
		return nil
	}
	if seen.unheard && before.Tries == unsearched && same(before, found) {
		candidates = keepHeard(&found, before, candidates, seen.sound.Tracks)
	}
	found.Candidates, found.Sound, found.Albums, found.Unheard = candidates, seen.sound, seen.albums, seen.unheard
	return s.keepFound(ctx, found)
}

// keepFound checks the files of a searched folder, reports a sure hit and
// stores its row. The check
// comes last: a search that failed would have read them for nothing.
func (s *Service) keepFound(ctx context.Context, found model.Found) error {
	found.Damaged = s.damaged(ctx, found.Folder)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Reported first, as in searchAgain.
	if err := s.report(found); err != nil {
		return err
	}
	return s.matches.Set(found)
}

// units gives each album folder below auto, preview and bootleg what it holds:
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
				unit.HasM4B = unit.HasM4B || strings.EqualFold(path.Ext(f.Name), ".m4b")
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
	if len(parts) < 2 || !slices.Contains(listed, parts[0]) {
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

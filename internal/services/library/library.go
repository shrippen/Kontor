// Package library keeps the catalogue in step with the music files.
package library

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"runtime"
	"slices"
	"sync"

	"kontor/internal/checks"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/settings"
)

// ErrNoScan means the catalogue is empty: beets' folders could not be
// matched to the disk's spelling.
var ErrNoScan = errors.New("the catalogue is empty; run kontor scan first")

// ErrNotLibrary means the folder lacks the mark Kontor gave its library:
// another disk, or one not mounted, in its place.
var ErrNotLibrary = errors.New("this is not the library Kontor knows: is it mounted? If its file .kontor-library is gone, run kontor adopt (with read_only: false, as it writes that file)")

// ErrEmpty means a library that had albums has none now.
var ErrEmpty = errors.New("no music in the library; is it mounted?")

// batch is how many albums go into one transaction.
const batch = 100

// Service reads the library. It changes a music file only through
// services/change, once the owner has seen the preview (edit.go).
type Service struct {
	taskers  taskers // see UseTasks
	albums   *repos.Albums
	marks    *repos.Mark
	folders  files.Folders
	rules    *paths.Rules
	config   string // the folder of kontor.yaml; "": its rules cannot be saved
	progress progress
	edits    edits
	wanting  wanting
	proposed proposed
	loud     loud                            // recomputing loudness (Z-04)
	printer  Printer                         // nil: no fingerprints for doubles (Z-06)
	spectrum Spectrum                        // nil: no highs are measured (Z-10)
	rated    func(path string) (bool, error) // nil: ratings in MP3 are not seen
	sound    sound                           // checking tags against it (#290)
	shown    remembered                      // the example of the path rules
	source   source                          // what albums are compared with
	tags     settings.Tags
	many     *many          // nil: no runs over many albums
	answers  *repos.Answers // nil: no English names for spellings
	pictures Pictures       // see UsePictures
	player   Converting     // nil: nothing is converted to be listened to
}

// New returns the service; rules say where an album belongs.
func New(albums *repos.Albums, marks *repos.Mark, folders files.Folders, rules *paths.Rules) *Service {
	return &Service{albums: albums, marks: marks, folders: folders, rules: rules}
}

// Result counts what a scan did.
type Result struct {
	Albums int // in the library now
	Read   int // new or changed
	Gone   int
}

// Scan reads every album that is new, has changed since the last time or
// could not be read then.
// Stopped halfway, the next scan goes on from there.
func (s *Service) Scan(ctx context.Context) (Result, error) {
	return s.ScanWithin(ctx, func(scan func() error) error { return scan() })
}

// ScanWithin is Scan run inside within, which may refuse it, e.g. while it
// cannot take a lock; the pages learn why from Progress all the same.
func (s *Service) ScanWithin(ctx context.Context, within func(scan func() error) error) (Result, error) {
	return s.read(ctx, within, model.ReadChanged)
}

// Rebuild is ScanWithin that reads every album anew, so that nothing of the
// catalogue is taken on trust (A-04). Each album is replaced in one step:
// broken off, the catalogue still holds all of them, and a further call ends
// the work. What it keeps of a shut folder stays.
func (s *Service) Rebuild(ctx context.Context, within func(scan func() error) error) (Result, error) {
	return s.read(ctx, within, model.ReadAll)
}

func (s *Service) read(ctx context.Context, within func(scan func() error) error, mode model.Reading) (Result, error) {
	s.progress.start()
	var result Result
	err := within(func() error {
		var err error
		result, err = s.scan(ctx, mode)
		return err
	})
	s.progress.end(result, err)
	return result, err
}

func (s *Service) scan(ctx context.Context, mode model.Reading) (Result, error) {
	if err := s.identify(); err != nil {
		return Result{}, err
	}
	now, bare, err := scan.List(ctx, s.folders, model.RootLibrary)
	shut, err := scan.Open(err)
	if err != nil {
		return Result{}, err
	}
	before, err := s.albums.Files()
	if err != nil {
		return Result{}, err
	}

	kept, gone := unseen(before, now, shut)
	if len(now) == 0 && len(gone) > 0 {
		return Result{}, ErrEmpty
	}
	if err := s.keepShut(shut); err != nil {
		return Result{}, err
	}

	again, err := s.again()
	if err != nil {
		return Result{}, err
	}

	changed, same := toRead(now, before, again, mode)
	slices.Sort(changed)
	if slices.ContainsFunc(changed, func(folder string) bool { return before[folder] == nil }) {
		s.progress.lack() // until the scan ends well
	}
	s.progress.reading(0, len(changed))

	result := Result{Albums: len(now) + len(kept), Read: len(changed), Gone: len(gone)}
	if err := s.readAll(ctx, changed, now, same); err != nil {
		return result, err
	}
	if err := s.albums.Drop(gone); err != nil {
		return result, err
	}
	if err := s.albums.FollowKept(); err != nil {
		return result, err
	}
	maps.Copy(now, kept)
	return result, s.proposals(now, bare, shut)
}

// toRead names the folders to read: all for ReadAll, else the changed ones and
// those of again. same are the ones whose files are as before, but for a mark
// to read them again.
func toRead(now, before map[string][]model.File, again map[string]bool, mode model.Reading) (folders []string, same map[string]bool) {
	same = map[string]bool{}
	for folder, list := range now {
		unchanged := scan.Same(before[folder], list)
		if unchanged || scan.SameButMarked(before[folder], list) {
			same[folder] = true
		}
		if mode == model.ReadAll || again[folder] || !unchanged {
			folders = append(folders, folder)
		}
	}
	return folders, same
}

// proposals stores what the maintenance pages show and propose beyond each album's
// own files: the folder the rules want, the folders without music, the
// lyrics left in them, and the albums' plain lyrics.
func (s *Service) proposals(albums, bare map[string][]model.File, shut model.Shut) error {
	if err := s.wantAnew(); err != nil {
		return err
	}
	if err := s.albums.SetTree(bare, append(checks.Unread(bare), shut...), checks.Foreign(scan.Music, albums, bare)); err != nil {
		return err
	}
	rest := checks.Leftovers(slices.Collect(maps.Keys(albums)), bare)
	if err := s.albums.SetLeftovers(rest); err != nil {
		return err
	}
	if err := s.albums.SetStrays(checks.Strays(rest, albums, bare)); err != nil {
		return err
	}
	return s.albums.SetPlains(checks.Plains(albums))
}

// again names the albums to read whether they changed or not: what could
// not be read may have been the network.
func (s *Service) again() (map[string]bool, error) {
	broken, err := s.albums.Broken()
	if err != nil {
		return nil, err
	}
	uncovered, err := s.albums.Uncovered()
	if err != nil {
		return nil, err
	}
	marked, err := s.albums.Reread()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, folder := range slices.Concat(broken, uncovered, marked) {
		out[folder] = true
	}
	return out, nil
}

// readAll opens the files of many albums at once and stores them in
// batches:
//
//	folders ─► workers read files ─► one writer ─► kontor.db
func (s *Service) readAll(ctx context.Context, folders []string, files map[string][]model.File, same map[string]bool) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	todo, done := make(chan string), make(chan model.Entry)
	go func() {
		defer close(todo)
		for _, folder := range folders {
			select {
			case todo <- folder:
			case <-ctx.Done():
				return
			}
		}
	}()

	var workers sync.WaitGroup
	for range runtime.NumCPU() {
		workers.Go(func() {
			for folder := range todo {
				found, err := scan.Read(s.folders, model.Place{Root: model.RootLibrary, Rel: folder}, files[folder])
				if err != nil {
					cancel(err)
					return
				}
				done <- s.entry(found)
			}
		})
	}
	go func() {
		workers.Wait()
		close(done)
	}()

	// After an error the rest is taken in but not stored, so no worker hangs.
	if err := s.store(done, len(folders), same); err != nil {
		cancel(err)
		for range done {
		}
	}
	return context.Cause(ctx)
}

// entry sums a folder up for the catalogue, with its cover. A cover that
// cannot be read is left out and read again next time.
func (s *Service) entry(found model.Folder) model.Entry {
	entry := checks.Entry(found)
	var err error
	if entry.Cover, err = scan.AlbumCover(s.folders, entry); err != nil {
		slog.Warn("cover", "folder", found.Place.Rel, "err", err)
	}
	return entry
}

// store writes the albums read; same are those whose files are as before.
func (s *Service) store(done <-chan model.Entry, total int, same map[string]bool) error {
	stored := 0
	var pending []model.Entry
	flush := func() error {
		err := s.albums.Renew(pending, same)
		stored += len(pending)
		pending = pending[:0]
		slog.Info("library read", "albums", stored, "of", total)
		s.progress.reading(stored, total)
		return err
	}

	for entry := range done {
		pending = append(pending, entry)
		if len(pending) < batch {
			continue
		}
		if err := flush(); err != nil {
			return err
		}
	}
	if len(pending) == 0 {
		return nil
	}
	return flush()
}

// identify makes sure the folder is the library Kontor marked. A catalogue
// that knows no mark yet takes the one the folder carries, which writes
// only to kontor.db, so a read-only library is guarded from then on too.
func (s *Service) identify() error {
	found, err := scan.Mark(s.folders)
	if err != nil {
		return err
	}
	is, err := s.marks.Compare(found)
	if err != nil {
		return err
	}
	if is == repos.LibraryOther {
		return ErrNotLibrary
	}
	return nil
}

// Found is how many albums and folders have a hint, each once.
func (s *Service) Found() (model.Count, error) {
	hints, err := s.Hints()
	if err != nil {
		return model.Count{}, err
	}
	kinds := map[string][]model.HintKind{}
	for _, h := range hints {
		kinds[h.Card.Folder] = append(kinds[h.Card.Folder], h.Kind)
	}
	return model.CountHints(kinds), nil
}

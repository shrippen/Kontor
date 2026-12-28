package library

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"slices"
	"sync"
	"sync/atomic"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/jobs"
)

// Where the albums belong (wanted) holds for the files as they are: a change
// drops the proposals of the albums it touches, and may free or take the folder
// another one wants. So all are worked out anew, without waiting for a scan:
//
//	change ─► Changed ─► job ─┐
//	run    ─► once at its end ┼─► want ─► wanted
//	page   ─► if still behind ┘
const runWanted jobs.Kind = "library.wanted"

// wanting remembers what the proposals hold for.
type wanting struct {
	mu sync.Mutex
	// goesOn says whether a run over many albums waits or runs; nil: there are
	// no runs. See FollowRuns.
	goesOn func() bool
	// atEnd is set once a run works the proposals out at its end: its job still
	// counts as running, but a change from then on is followed like any other.
	atEnd atomic.Bool
	// ended is what change.Service.Ended said when they were worked out; 0
	// also before the first change, when the last scan's still hold.
	ended int64
}

// FollowRuns tells how to ask whether a run over many albums waits or runs;
// see RunBegins. Call it before the pages are served.
func (s *Service) FollowRuns(goesOn func() bool) { s.wanting.goesOn = goesOn }

// Changed has the proposals worked out anew after a change of the files
// (change.OnApplied). It does not block.
func (s *Service) Changed([]string) {
	queue := s.shown.queue
	if queue == nil || s.running() {
		return
	}
	// One that waits will see this change; one that runs may have read before it.
	if slices.ContainsFunc(queue.List(), func(one jobs.Listed) bool { return one.Kind == runWanted && !one.Running }) {
		return
	}
	job := jobs.Job{Kind: runWanted, Run: func(context.Context) error {
		s.Settle()
		return nil
	}}
	if err := queue.Add(job); err != nil {
		slog.Warn("where the albums belong", "err", err) // the next page works it out
	}
}

func (s *Service) running() bool {
	return s.wanting.goesOn != nil && !s.wanting.atEnd.Load() && s.wanting.goesOn()
}

// RunBegins holds the proposals back while a run goes on; end catches up once
// for all its changes.
func (s *Service) RunBegins() (end func()) {
	s.wanting.atEnd.Store(false)
	return func() {
		s.wanting.atEnd.Store(true)
		s.catchUp()
	}
}

// Settle catches up, but not while a run goes on: that does it once, at its end.
func (s *Service) Settle() {
	if !s.running() {
		s.catchUp()
	}
}

// catchUp works the proposals out if a change ended since they were. A failure
// leaves them as they are; the next scan tells.
func (s *Service) catchUp() {
	if s.edits.changes == nil {
		return
	}
	s.wanting.mu.Lock()
	defer s.wanting.mu.Unlock()

	ended, err := s.edits.changes.Ended()
	if err == nil && s.wanting.ended == ended {
		return
	}
	if err == nil {
		err = s.wantAt(ended)
	}
	if err != nil {
		slog.Warn("where the albums belong", "err", err)
	}
}

// wantAnew works the proposals out, as a scan does: the rules may have changed.
func (s *Service) wantAnew() error {
	if s.edits.changes == nil {
		return s.want()
	}
	s.wanting.mu.Lock()
	defer s.wanting.mu.Unlock()

	ended, err := s.edits.changes.Ended()
	if err != nil {
		return err
	}
	return s.wantAt(ended)
}

// wantAt is want for this many changes; the caller holds wanting.mu.
func (s *Service) wantAt(ended int64) error {
	if err := s.want(); err != nil {
		return err
	}
	s.wanting.ended = ended
	return nil
}

// want works out, for every album, the folder the path rules want, and
// keeps those that differ for the maintenance page. All albums each time,
// as the rules may have changed since the last scan.
func (s *Service) want() error {
	folders, err := s.albums.Folders()
	if err != nil {
		return err
	}
	firsts, among, err := s.firstTracks()
	if err != nil {
		return err
	}
	wanted := map[string]model.Wanted{}
	users := usersOf(folders)
	for _, f := range firsts {
		to, err := place(s.rules, f, among)
		if err != nil {
			return err
		}
		if to.dir == "" {
			wanted[f.folder] = model.Wanted{NoPath: true}
			continue
		}
		if to.dir == f.folder {
			continue
		}
		users.want(f.folder, to.dir)

		when, err := s.escaped(f, among)
		if err != nil {
			return err
		}
		wanted[f.folder] = model.Wanted{Path: to.dir, Rule: when}
	}

	// A folder another album is in, or several want, is no proposal: two
	// albums %aunique cannot tell apart would end up in one.
	for folder, w := range wanted {
		if users.clash(folder, w.Path) {
			delete(wanted, folder)
		}
	}
	return s.albums.SetWanted(wanted)
}

// escaped is the condition of the special rule an album did not follow,
// perhaps on purpose, e.g. a soundtrack beside its artist: when the
// general rule wants it where it is. "" otherwise, also when the general
// rule gives no name; then it is a plain mistake. "ann/Fog" for
// "Ann/Fog" still escaped only the special rule.
func (s *Service) escaped(f first, among *paths.Catalogue) (string, error) {
	when, general, err := s.rules.Special(f.tags, path.Ext(f.name), among, f.folder)
	if errors.Is(err, paths.ErrTags) {
		return "", nil
	}
	if err != nil || !model.SameAnyCase(path.Dir(general), f.folder) {
		return "", err
	}
	return when, nil
}

// first is the first readable track of an album.
type first struct {
	folder, name string
	tags         model.Tags
}

// firstTracks reads the first track of every album, and puts them all in
// a catalogue for %aunique: an album's path depends on the others.
func (s *Service) firstTracks() ([]first, *paths.Catalogue, error) {
	var out []first
	among := paths.NewCatalogue()
	err := s.albums.FirstTracks(func(folder, name string, tags model.Tags) error {
		out = append(out, first{folder: folder, name: name, tags: tags})
		among.Add(folder, tags)
		return nil
	})
	return out, among, err
}

package originals

import (
	"context"
	"sync"

	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
)

// What the page of the originals shows. It reads the database alone:
//
//	no scan of backup yet, or an original came back ─► job: scan backup
//	anything written or read since ─► compare anew, else as remembered

// askRead is the job that reads backup for the page.
const askRead jobs.Kind = "originals.read"

// matchCache remembers the matches until something is written or read.
type matchCache struct {
	beat func() (int64, error) // another number after each write; nil: nothing is remembered

	mu      sync.Mutex
	at      matchKey
	known   bool
	matches []Match
}

type matchKey struct {
	beat int64
	read readState
}

// Review is the originals, grouped by what the owner can do with them.
type Review struct {
	Ready, Unchecked, Unsure, NoBook, Failed []Match

	Checking books.Progress
	Reading  bool   // backup is read for the page
	ReadErr  string // why that failed
	CanCheck bool   // ffmpeg is there
	CanMove  bool   // not while read-only
	Moving   map[string]bool
	Refused  *Refusal // why the last one was not moved, or nil
	GaveUp   bool     // a move by its button was given up after restarts
}

// UseBeat has the matches remembered while beat stays the same.
func (s *Service) UseBeat(beat func() (int64, error)) {
	if s.backup != nil {
		s.backup.kept.beat = beat
	}
}

// HasOriginals says whether kontor.yaml names a folder of originals.
func (s *Service) HasOriginals() bool { return s.backup != nil }

// matched is the matches of compare without what was retired since, remembered.
// Nobody may change them.
func (s *Service) matched() ([]Match, error) {
	cache := &s.backup.kept
	if cache.beat == nil {
		return s.matchedNow()
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()

	// Asked before comparing: what is written meanwhile counts the next time.
	beat, err := cache.beat()
	if err != nil {
		return nil, err
	}
	read, err := s.readNow()
	if err != nil {
		return nil, err
	}
	at := matchKey{beat, read}
	if cache.known && cache.at == at {
		return cache.matches, nil
	}

	found, err := s.matchedNow()
	if err != nil {
		return nil, err
	}
	cache.at, cache.known, cache.matches = at, true, found
	return cache.matches, nil
}

func (s *Service) matchedNow() ([]Match, error) {
	found, err := s.compare()
	if err != nil {
		return nil, err
	}
	return s.backup.present(found.matches)
}

// Warm compares after a job, so that the page need not.
func (s *Service) Warm() {
	if s.backup.kept.beat != nil {
		_, _ = s.matched() // else the page does, and tells
	}
}

// Review groups the originals for the page, and has backup read if the
// catalogue cannot know it.
func (s *Service) Review() (Review, error) {
	var out Review
	if s.backup == nil {
		return out, books.ErrNoBackup
	}
	if err := s.readForPage(); err != nil {
		return out, err
	}

	// The queues first: a job that ends meanwhile must not leave the page
	// without its result.
	moving := s.movingAll()
	out.Checking, out.Refused = s.Checking(), s.backup.refused.Load()
	out.Reading, out.ReadErr = s.reading()
	matches, err := s.matched()
	if err != nil {
		return out, err
	}

	out.CanCheck = s.backup.decoder != nil
	fixes, _ := s.books.Queues()
	out.CanMove = fixes != nil && fixes.Serving()
	out.Moving = map[string]bool{}
	for _, one := range matches {
		if moving[one.Name] {
			out.Moving[one.Name] = true
		}
		out.GaveUp = out.GaveUp || fixes != nil && books.GivenUp(fixes, askRetire, one.Name) != nil
		group := out.group(one)
		*group = append(*group, one)
	}
	return out, nil
}

func (r *Review) group(m Match) *[]Match {
	// Not yet read: nothing can be said of it.
	unread := m.Why == WhyBackup || m.Why == WhyLibraries || m.Why == WhyUnread
	switch {
	case m.MayGo():
		return &r.Ready
	case m.Check == CheckFailed:
		return &r.Failed
	case m.Kind == MatchNone:
		return &r.NoBook
	case toCheck(m) || unread:
		return &r.Unchecked
	}
	return &r.Unsure
}

// readForPage queues a scan of backup if there was none, or an original came
// back since. One that failed is not tried again until another comes back.
func (s *Service) readForPage() error {
	queue := s.backup.queue
	if queue == nil || queue.Busy(askRead, "") || queue.Busy(askCheck, "") {
		return nil
	}
	now, err := s.backup.changed()
	if err != nil {
		return err
	}
	if last := s.backup.last.Load(); last != nil && last.returns == now.returns {
		return nil
	}
	if failed := s.backup.failed.Load(); failed != nil && failed.returns == now.returns {
		return nil
	}

	// What a button did before is no result of this read.
	s.backup.refused.Store(nil)
	return queue.Add(jobs.Job{Kind: askRead, Run: s.readJob})
}

func (s *Service) readJob(ctx context.Context) error {
	_, err := s.ScanOriginals(ctx)
	if err == nil {
		s.Warm()
	}
	return err
}

// reading says whether backup is read for the page, or why the last scan of it
// failed.
func (s *Service) reading() (bool, string) {
	if s.backup.queue != nil && s.backup.queue.Busy(askRead, "") {
		return true, ""
	}
	if failed := s.backup.failed.Load(); failed != nil {
		return false, failed.why
	}
	return false, ""
}

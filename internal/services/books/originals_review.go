package books

import (
	"context"
	"sync"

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

	Checking Progress
	Reading  bool   // backup is read for the page
	ReadErr  string // why that failed
	CanCheck bool   // ffmpeg is there
	CanMove  bool   // not while read-only
	Moving   map[string]bool
	Refused  *Refusal // why the last one was not moved, or nil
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

// warm compares after a job, so that the page need not.
func (s *Service) warm() {
	if s.backup.kept.beat != nil {
		_, _ = s.matched() // else the page does, and tells
	}
}

// Review groups the originals for the page, and has backup read if the
// catalogue cannot know it.
func (s *Service) Review() (Review, error) {
	var out Review
	if s.backup == nil {
		return out, ErrNoBackup
	}
	if err := s.readForPage(); err != nil {
		return out, err
	}
	matches, err := s.matched()
	if err != nil {
		return out, err
	}

	out.Checking, out.Refused = s.Checking(), s.backup.refused.Load()
	out.CanCheck = s.backup.decoder != nil
	out.CanMove = s.in != nil && s.in.Fixes.Serving()
	out.Reading, out.ReadErr = s.reading()
	out.Moving = map[string]bool{}
	for _, one := range matches {
		if s.moving(one.Name) {
			out.Moving[one.Name] = true
		}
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
// back since. One that failed is not tried again by itself.
func (s *Service) readForPage() error {
	queue := s.backup.queue
	if queue == nil || queue.Busy(askRead, "") || queue.Busy(askCheck, "") {
		return nil
	}
	if last := s.backup.last.Load(); last != nil {
		returned, err := s.backup.store.Returned()
		if err != nil || returned == last.returned {
			return err
		}
	} else if queue.Err(askRead, "") != nil {
		return nil
	}

	return queue.Add(jobs.Job{Kind: askRead, Run: s.readJob})
}

func (s *Service) readJob(ctx context.Context) error {
	_, err := s.ScanOriginals(ctx)
	if err == nil {
		s.warm()
	}
	return err
}

// reading says whether backup is read for the page, or why it could not be.
func (s *Service) reading() (bool, string) {
	queue := s.backup.queue
	if queue == nil {
		return false, ""
	}
	if queue.Busy(askRead, "") {
		return true, ""
	}
	err := queue.Err(askRead, "")
	if _, whole := s.backup.whole(); err == nil || whole {
		return false, ""
	}
	return false, err.Error()
}

package inbox

import (
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// A preview the owner asked for that failed as MusicBrainz was busy or not
// reachable is asked for again:
//
//	preview fails ─5 min─► try 1 ─15 min─► try 2 ─60 min─► try 3 ─► the problem stays
//	                         │ any click for the folder, a new search, a change
//	                         ▼ of its files or another preview ends it
//
// The wait is a row of the journal, so it outlives a restart; when it is over,
// the preview goes into the queue like a click.
var retryWaits = []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour}

const (
	// retryQueue is the name of the waits in the journal.
	retryQueue = "again"
	// retryFull is the wait when the queue has no room.
	retryFull = time.Minute
)

// Retry is the next try of a preview, as the row says it.
type Retry struct {
	At      time.Time
	Try, Of int // "2 of 3"
}

// pending is one waiting preview: what was asked, and the row it failed on.
// Folder names are bytes: they need not be UTF-8.
type pending struct {
	Release  string              `json:"release,omitempty"`
	Old      []byte              `json:"old,omitempty"`
	Mode     prepare.PreviewMode `json:"mode,omitempty"`
	Since    stamp               `json:"since"`
	Searched time.Time           `json:"searched"`
	Problem  []byte              `json:"problem"`
	Planned  int64               `json:"planned,omitempty"` // the newest preview then
	Try      int                 `json:"try"`               // the one that comes, from 1
	At       time.Time           `json:"at"`

	seq  int64  // of its row, 0: none
	stop func() // ends the timer
}

// retries are the previews that wait, by folder.
type retries struct {
	mu      sync.Mutex
	by      map[string]*pending
	journal jobs.Journal // nil: a restart forgets them
}

// holds says whether f is still the row the preview failed on: any new search
// or try changes it.
func (p *pending) holds(f model.Found) bool {
	was := model.Found{Changed: p.Since.Changed, Files: p.Since.Files, Bytes: p.Since.Bytes}
	return same(was, f) && p.Searched.Equal(f.Searched) && string(p.Problem) == f.Problem
}

// KeepRetries has the waiting previews kept in journal, and takes up those a
// restart cut off. Call it before anything is served.
func (s *Service) KeepRetries(journal jobs.Journal) error {
	s.retries.mu.Lock()
	s.retries.journal = journal
	s.retries.mu.Unlock()

	rows, err := journal.List(retryQueue)
	if err != nil {
		return err
	}
	for _, row := range rows {
		p := &pending{seq: row.Seq}
		if err := json.Unmarshal(row.Data, p); err != nil {
			slog.Warn("a waiting preview is dropped", "folder", row.Key, "err", err)
			s.unkeep(p)
			continue
		}
		s.arm(row.Key, p, p.At.Sub(s.now()))
	}
	return nil
}

// retryLaterOn has the preview a asked for, which failed on MusicBrainz, come
// again, unless it had all its tries.
func (s *Service) retryLaterOn(a ask) error {
	if a.try >= len(retryWaits) {
		return nil
	}
	f, err := s.known(a.folder)
	if err != nil {
		return err
	}
	planned, err := s.changes.Planned(a.folder)
	if err != nil {
		return err
	}
	wait := retryWaits[a.try]
	p := &pending{Release: a.release, Old: []byte(a.old), Mode: a.mode, Since: stamp{f.Changed, f.Files, f.Bytes},
		Searched: f.Searched, Problem: []byte(f.Problem), Planned: planned.ID, Try: a.try + 1, At: s.now().Add(wait)}
	s.keepRetry(a.folder, p)
	s.arm(a.folder, p, wait)
	return nil
}

// keepRetry writes the row of p. Without one the preview still comes, but not
// after a restart.
func (s *Service) keepRetry(folder string, p *pending) {
	journal := s.journalOfRetries()
	if journal == nil {
		return
	}
	data, err := json.Marshal(p)
	if err == nil {
		p.seq, err = journal.Add(retryQueue, string(askPreview), folder, data)
	}
	if err != nil {
		slog.Warn("keep a waiting preview", "folder", folder, "err", err)
	}
}

func (s *Service) journalOfRetries() jobs.Journal {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()
	return s.retries.journal
}

// unkeep drops the row of p.
func (s *Service) unkeep(p *pending) {
	journal := s.journalOfRetries()
	if journal == nil || p.seq == 0 {
		return
	}
	if err := journal.Drop(retryQueue, p.seq); err != nil {
		slog.Warn("forget a waiting preview", "err", err)
	}
}

// arm has p tried once wait is over.
func (s *Service) arm(folder string, p *pending, wait time.Duration) {
	s.endRetry(folder, s.waitingRetry(folder)) // one wait per folder

	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()

	if s.retries.by == nil {
		s.retries.by = map[string]*pending{}
	}
	s.retries.by[folder] = p
	p.stop = s.after(wait, func() { s.retryNow(folder, p) })
}

func (s *Service) waitingRetry(folder string) *pending {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()
	return s.retries.by[folder]
}

// endRetry forgets p, unless another one took its place meanwhile; nil is
// nothing.
func (s *Service) endRetry(folder string, p *pending) {
	if p == nil {
		return
	}
	s.retries.mu.Lock()
	ours := s.retries.by[folder] == p
	if ours {
		delete(s.retries.by, folder)
		p.stop()
	}
	s.retries.mu.Unlock()

	if ours {
		s.unkeep(p)
	}
}

// retryNow queues the preview of p, if the folder is still as it failed and
// nobody made a preview since.
func (s *Service) retryNow(folder string, p *pending) {
	if s.waitingRetry(folder) != p {
		return
	}
	f, err := s.known(folder)
	planned, failed := s.changes.Planned(folder)
	if errors.Is(err, ErrNoFolder) || err == nil && failed == nil && (!p.holds(f) || planned.ID != p.Planned) {
		s.endRetry(folder, p)
		return
	}
	if err = errors.Join(err, failed); err == nil {
		err = s.enqueue(ask{kind: askPreview, folder: folder, release: p.Release, mode: p.Mode, old: string(p.Old), try: p.Try})
	}
	if err == nil {
		return // enqueue ended the wait
	}

	// The queue is full, or the database is busy: the same try a bit later.
	slog.Warn("queue a preview again", "folder", folder, "err", err)
	later := *p
	later.At, later.seq = s.now().Add(retryFull), 0
	s.endRetry(folder, p)
	s.keepRetry(folder, &later)
	s.arm(folder, &later, retryFull)
}

// retryOf is the next try of the row f, nil if none waits.
func (s *Service) retryOf(f model.Found) *Retry {
	p := s.waitingRetry(f.Folder)
	if p == nil || !p.holds(f) {
		return nil
	}
	return &Retry{At: p.At, Try: p.Try, Of: len(retryWaits)}
}

// afterFunc is time.AfterFunc; tests set their own clock.
func afterFunc(wait time.Duration, run func()) (stop func()) {
	timer := time.AfterFunc(wait, run)
	return func() { timer.Stop() }
}

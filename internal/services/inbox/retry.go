package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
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
// The youngest ask wins: while one for the folder is in the queue, nothing
// waits for it.
//
// The wait is a row of the journal, so it outlives a restart; when it is over,
// the preview goes into the queue like a click, one retry at a time:
//
//	waits ──tick──► queued ──job over──► tick ──► the next one that is due
var retryWaits = []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour}

const (
	// retryQueue is the name of the waits in the journal.
	retryQueue = "again"
	// retryFull is the wait when the queue has no room.
	retryFull = time.Minute
	// retryBeat is the longest the timer runs: it stands still while the
	// machine sleeps, the time of day does not.
	retryBeat = time.Minute
)

// Retry is the next try of a preview, as the row says it.
type Retry struct {
	At      time.Time
	Try, Of int  // "2 of 3"
	Soon    bool // At is past, another retry goes first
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

	seq int64 // of its row, 0: none
}

// retries are the previews that wait, by folder.
type retries struct {
	// asking is held from claiming a wait until its folder's job is queued, by
	// a click and by the tick: so a retry never lands behind a click.
	asking sync.Mutex

	mu      sync.Mutex // guards what follows; never held for the disk
	by      map[string]*pending
	journal jobs.Journal // nil: a restart forgets them
	stop    func()       // ends the timer
	queued  bool         // a retry is in the queue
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
		// The program ended between saving a click and dropping the wait.
		if s.asksFor(row.Key) > 0 {
			s.unkeep(p)
			continue
		}
		s.await(row.Key, p)
	}
	return nil
}

// retryLaterOn has the preview a asked for, which failed on MusicBrainz, come
// again, unless it had all its tries or another ask for the folder waits.
func (s *Service) retryLaterOn(a ask) error {
	if a.try >= len(retryWaits) {
		return nil
	}
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()
	if s.asksFor(a.folder) > 1 { // one is the job that failed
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
	// Without the monotonic clock: At is a time of day.
	at := s.now().Add(retryWaits[a.try]).Round(0)
	p := &pending{Release: a.release, Old: []byte(a.old), Mode: a.mode, Since: stamp{f.Changed, f.Files, f.Bytes},
		Searched: f.Searched, Problem: []byte(f.Problem), Planned: planned.ID, Try: a.try + 1, At: at}
	s.keepRetry(a.folder, p)
	s.await(a.folder, p)
	return nil
}

// asksFor counts the asks for the folder that wait or run.
func (s *Service) asksFor(folder string) (n int) {
	if s.orders.holds(folder) {
		n++
	}
	for _, one := range s.queue.List() {
		if one.Key == folder && slices.Contains(keptAsks, one.Kind) {
			n++
		}
	}
	return n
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

// unkeep drops the row of p; nil is nothing.
func (s *Service) unkeep(p *pending) {
	journal := s.journalOfRetries()
	if journal == nil || p == nil || p.seq == 0 {
		return
	}
	if err := journal.Drop(retryQueue, p.seq); err != nil {
		slog.Warn("forget a waiting preview", "err", err)
	}
}

// await has p tried once its time has come, instead of what waited for the
// folder.
func (s *Service) await(folder string, p *pending) {
	s.unkeep(s.claim(folder))
	s.putBack(folder, p)
}

// claim takes the wait of the folder, nil if none: it is the caller's then.
func (s *Service) claim(folder string) *pending {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()

	p := s.retries.by[folder]
	delete(s.retries.by, folder)
	return p
}

// putBack has a claimed wait go on, unless another took its place; nil is
// nothing. Its row stays as it is.
func (s *Service) putBack(folder string, p *pending) {
	if p == nil {
		return
	}
	s.retries.mu.Lock()
	if s.retries.by == nil {
		s.retries.by = map[string]*pending{}
	}
	if s.retries.by[folder] == nil {
		s.retries.by[folder] = p
	}
	s.retries.mu.Unlock()
	s.wake()
}

func (s *Service) waitingRetry(folder string) *pending {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()
	return s.retries.by[folder]
}

// wake sets the one timer of all waits to the first that is due, a retryBeat
// ahead at most. With a retry in the queue its end wakes again.
func (s *Service) wake() {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()

	if s.retries.stop != nil {
		s.retries.stop()
		s.retries.stop = nil
	}
	if s.retries.queued || len(s.retries.by) == 0 {
		return
	}
	wait := retryBeat
	for _, p := range s.retries.by {
		wait = min(wait, p.At.Sub(s.now()))
	}
	s.retries.stop = s.after(max(wait, 0), s.tick)
}

// tick queues the retry that is due longest.
func (s *Service) tick() {
	s.retries.asking.Lock()
	for folder := s.due1st(); folder != "" && !s.retryNow(folder); folder = s.due1st() {
	}
	s.retries.asking.Unlock()
	s.wake()
}

// due1st is the folder whose retry is due longest; "" if none is, or one is in
// the queue.
func (s *Service) due1st() (folder string) {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()

	if s.retries.queued {
		return ""
	}
	now := s.now()
	var first time.Time
	for name, p := range s.retries.by {
		if p.At.After(now) {
			continue
		}
		order := p.At.Compare(first)
		if folder == "" || order < 0 || order == 0 && name < folder {
			folder, first = name, p.At
		}
	}
	return folder
}

// retryNow queues the preview the folder waits for, if it is still as it
// failed, nothing else is asked for it and nobody made a preview since. It says false if the wait was
// dropped, so the next one may come. asking is held.
func (s *Service) retryNow(folder string) (done bool) {
	p := s.claim(folder)
	if p == nil {
		return false
	}
	if s.asksFor(folder) > 0 {
		s.unkeep(p)
		return false
	}
	f, err := s.known(folder)
	planned, failed := s.changes.Planned(folder)
	if errors.Is(err, ErrNoFolder) || err == nil && failed == nil && (!p.holds(f) || planned.ID != p.Planned) {
		s.unkeep(p)
		return false
	}
	if err = errors.Join(err, failed); err == nil {
		s.setQueued(true) // before the job can end
		err = s.add(ask{kind: askPreview, folder: folder, release: p.Release, mode: p.Mode, old: string(p.Old), try: p.Try})
	}
	if err == nil {
		s.unkeep(p)
		return true
	}

	// The queue is full, or the database is busy: the same try a bit later.
	slog.Warn("queue a preview again", "folder", folder, "err", err)
	later := *p
	later.At = s.now().Add(retryFull).Round(0)
	s.setQueued(false)
	s.putBack(folder, &later)
	return true
}

func (s *Service) setQueued(queued bool) {
	s.retries.mu.Lock()
	defer s.retries.mu.Unlock()
	s.retries.queued = queued
}

// retried is called when the job of a retry is over: the next one may come.
// One the end of the program cut short comes back, so it stays the one.
func (s *Service) retried(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.setQueued(false)
	s.wake()
}

// retryOf is the next try of the row f, nil if none waits.
func (s *Service) retryOf(f model.Found) *Retry {
	p := s.waitingRetry(f.Folder)
	if p == nil || !p.holds(f) {
		return nil
	}
	return &Retry{At: p.At, Try: p.Try, Of: len(retryWaits), Soon: !p.At.After(s.now())}
}

// afterFunc is time.AfterFunc; tests set their own clock.
func afterFunc(wait time.Duration, run func()) (stop func()) {
	timer := time.AfterFunc(wait, run)
	return func() { timer.Stop() }
}

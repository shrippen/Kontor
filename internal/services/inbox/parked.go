package inbox

import (
	"log/slog"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// An ask whose turn came while the inbox was away waits for it, as a row of the
// journal, also over a restart:
//
//	job fails, no inbox ─► row "away" ─► a pass finds the inbox ─► queue
//
// A newer click for the folder ends the wait.
const awayQueue = "away"

// park keeps a job for the return of the inbox.
func (s *Service) park(kind jobs.Kind, key string, data []byte) {
	journal := s.journalOfRetries()
	if journal == nil {
		return
	}
	if _, err := journal.Add(awayQueue, string(kind), key, data); err != nil {
		slog.Warn("keep a job for the inbox", "kind", kind, "key", key, "err", err)
	}
}

// parkAsk is park for an ask of one folder, unless a newer one waits.
func (s *Service) parkAsk(a ask) {
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()
	if s.asksFor(a.folder) > 1 { // one is the job that failed
		return
	}

	// The stamp of the click; the row has not changed while the inbox is away.
	since := a.Since
	if since == nil {
		var err error
		if since, err = s.clicked(a); err != nil {
			slog.Warn("keep a job for the inbox", "kind", a.kind, "key", a.folder, "err", err)
			return
		}
	}
	data, err := a.data(since)
	if err != nil || data == nil {
		return // not kept over a restart either
	}
	s.unpark(a.folder) // the newest ask wins
	s.park(a.kind, a.folder, data)
}

// parked are the rows that wait for the inbox.
func (s *Service) parked() []model.StoredJob {
	journal := s.journalOfRetries()
	if journal == nil {
		return nil
	}
	rows, err := journal.List(awayQueue)
	if err != nil {
		slog.Warn("list the jobs that wait for the inbox", "err", err)
	}
	return rows
}

// unpark forgets what waits under this key.
func (s *Service) unpark(key string) {
	for _, row := range s.parked() {
		if row.Key == key {
			s.dropParked(row.Seq)
		}
	}
}

func (s *Service) dropParked(seq int64) {
	if err := s.journalOfRetries().Drop(awayQueue, seq); err != nil {
		slog.Warn("forget a job that waited for the inbox", "err", err)
	}
}

// resumeParked queues what waited, once the inbox is back.
func (s *Service) resumeParked() {
	if !s.Writes() {
		return
	}
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()

	for _, row := range s.parked() {
		// Asked before the job is made, which may note it as waiting.
		if len(s.queue.List()) >= jobs.Limit {
			return // the next pass goes on
		}
		if s.asksFor(row.Key) > 0 {
			s.dropParked(row.Seq)
			continue
		}
		run, err := s.maker(jobs.Kind(row.Kind))(row.Key, row.Data)
		if err == nil {
			err = s.queue.Add(jobs.Job{Kind: jobs.Kind(row.Kind), Key: row.Key, Data: row.Data, Run: run})
		}
		if err != nil {
			slog.Warn("queue a job that waited for the inbox", "kind", row.Kind, "key", row.Key, "err", err)
		}
		s.dropParked(row.Seq)
	}
}

package jobs

import (
	"context"
	"errors"
	"log/slog"

	"kontor/internal/model"
)

// A job with Data outlives a restart, in a queue that has a journal:
//
//	Add ─► row ─► begins: a try is counted ─► done, failed, stopped: row gone
//	                                       ├► the program ends:      try taken back at once, row stays
//	                                       └► the program breaks down: row stays
//	Restore ─► per row: Resume of its kind makes the job anew ─► Serve

// maxTries is how often a job may begin without ever ending: it may be what
// brings the program down.
const maxTries = 3

var (
	// ErrGivenUp means a job began maxTries times and never ended.
	ErrGivenUp = model.Unavailable("given up: the program broke down three times during it")
	// ErrLater from a Maker means the job cannot come back now: its row stays
	// for a later start.
	ErrLater   = errors.New("not now")
	errUnknown = errors.New("no job of this kind is known")
)

// Journal keeps the jobs of queues, by their names.
type Journal interface {
	Add(queue, kind, key string, data []byte) (seq int64, err error)
	Try(queue string, seq int64) error
	Untry(queue string, seq int64) error
	Drop(queue string, seq int64) error
	List(queue string) ([]model.StoredJob, error)
}

// Maker makes a job of a kind anew from what was kept of it.
type Maker = func(key string, data []byte) (func(context.Context) error, error)

// Keep has the jobs with Data kept in journal under name. Call it before
// anything is added.
func (q *Queue) Keep(name string, journal Journal) { q.name, q.journal = name, journal }

// Later is the Maker of a kind that cannot come back now.
func Later(string, []byte) (func(context.Context) error, error) { return nil, ErrLater }

// Resume tells how a job of this kind comes back after a restart. Call it
// before Restore. A service without a queue (nil) has nothing to come back.
func (q *Queue) Resume(kind Kind, maker Maker) {
	if q == nil {
		return
	}
	q.makers[kind] = maker
}

// Restore queues the jobs the journal holds, in their order, however many.
// Call it before Serve.
func (q *Queue) Restore() error {
	if q.journal == nil {
		return nil
	}
	stored, err := q.journal.List(q.name)
	if err != nil {
		return err
	}
	for _, one := range stored {
		q.restore(one)
	}
	return nil
}

// restore queues one kept job, or gives it up.
func (q *Queue) restore(stored model.StoredJob) {
	kind := Kind(stored.Kind)
	if stored.Tries >= maxTries {
		slog.Warn("a job is given up", "kind", kind, "key", stored.Key, "tries", stored.Tries)
		q.drop(stored.Seq)
		q.mu.Lock()
		defer q.mu.Unlock()
		q.changes.Add(1)
		q.failed[name{kind, stored.Key}] = ErrGivenUp
		return
	}

	var run func(context.Context) error
	err := errUnknown
	if again, ok := q.makers[kind]; ok {
		run, err = again(stored.Key, stored.Data)
	}
	if errors.Is(err, ErrLater) {
		return
	}
	if err != nil {
		slog.Warn("a kept job is dropped", "kind", kind, "key", stored.Key, "err", err)
		q.drop(stored.Seq)
		return
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	q.queue(Job{Kind: kind, Key: stored.Key, Data: stored.Data, Run: run}, stored.Seq)
}

// keeps says whether the job has a row in the journal.
func (q *Queue) keeps(job Job) bool { return q.journal != nil && job.Data != nil }

// try counts that a job begins, and counts it no more as soon as the program
// ends: an orderly end is not the job's fault, and may not wait for it. Call
// ended once the job is over; it says whether the program was ending.
func (q *Queue) try(serving context.Context, job *asked) (ended func() bool) {
	q.count(job, q.journalTry)

	untried := make(chan struct{})
	stop := context.AfterFunc(serving, func() {
		defer close(untried)
		q.count(job, q.journalUntry)
	})
	return func() bool {
		if !stop() {
			<-untried
			return true
		}
		// The job may be back before the call above began: ctx ends its
		// children in no order.
		if serving.Err() == nil {
			return false
		}
		q.count(job, q.journalUntry)
		return true
	}
}

func (q *Queue) journalTry(seq int64) error   { return q.journal.Try(q.name, seq) }
func (q *Queue) journalUntry(seq int64) error { return q.journal.Untry(q.name, seq) }

// count changes the tries of the job's row, if it has one.
func (q *Queue) count(job *asked, change func(seq int64) error) {
	if !q.keeps(job.Job) {
		return
	}
	q.writing.Lock()
	defer q.writing.Unlock()

	q.mu.Lock()
	seq := job.seq
	q.mu.Unlock()
	if seq == 0 {
		return // stopped meanwhile
	}
	if err := change(seq); err != nil {
		slog.Warn("count the tries of a job", "kind", job.Kind, "key", job.Key, "err", err)
	}
}

// forget drops the row of a job that is over, unless Stop did.
func (q *Queue) forget(job *asked) {
	if !q.keeps(job.Job) {
		return
	}
	q.writing.Lock()
	defer q.writing.Unlock()

	q.mu.Lock()
	seq := job.seq
	job.seq = 0
	q.mu.Unlock()
	if seq != 0 {
		q.drop(seq)
	}
}

// drop forgets a row. One that stays comes back once: every job may be repeated.
func (q *Queue) drop(seq int64) {
	if err := q.journal.Drop(q.name, seq); err != nil {
		slog.Warn("forget a job", "queue", q.name, "seq", seq, "err", err)
	}
}

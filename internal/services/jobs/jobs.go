// Package jobs runs what the owner asks for in the background.
//
//	Add ─► queue (Limit) ─► Serve: one after the other ─► Run
//	 │                                                    │ fails
//	 └── Busy(kind, key)                                  └─► Err(kind, key)
//
// The queue lives in memory: a restart empties it.
package jobs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
)

// Limit is how many jobs wait for the one that runs.
const Limit = 16

// ErrFull means Limit jobs wait already.
var ErrFull = errors.New("the queue is full")

// Kind names what a job does; each block names its own.
type Kind string

// Job is one request: Key tells what it is for (a folder, a change).
type Job struct {
	Kind Kind
	Key  string
	Run  func(context.Context) error
}

// name is what Busy and Err are asked for.
type name struct {
	kind Kind
	key  string
}

// Queue holds the jobs.
type Queue struct {
	waiting chan Job
	serving atomic.Bool

	mu     sync.Mutex     // guards open and failed
	open   map[name]int   // jobs that wait or run
	failed map[name]error // the last failure, until a new job comes
}

// New returns an empty queue.
func New() *Queue {
	return &Queue{waiting: make(chan Job, Limit), open: map[name]int{}, failed: map[name]error{}}
}

// Add queues a job and forgets the last failure of its kind and key. It
// never waits.
func (q *Queue) Add(job Job) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	select {
	case q.waiting <- job:
	default:
		return ErrFull
	}

	n := name{job.Kind, job.Key}
	q.open[n]++
	delete(q.failed, n)
	return nil
}

// Busy says whether a job of this kind and key waits or runs.
func (q *Queue) Busy(kind Kind, key string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.open[name{kind, key}] > 0
}

// Err is why the last job of this kind and key failed, or nil.
func (q *Queue) Err(kind Kind, key string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.failed[name{kind, key}]
}

// Serving says whether Serve runs: else what is added only waits.
func (q *Queue) Serving() bool { return q.serving.Load() }

// Serve runs one job after the other until ctx ends. Call it once.
func (q *Queue) Serve(ctx context.Context) {
	q.serving.Store(true)
	defer q.serving.Store(false)

	for {
		select {
		case <-ctx.Done():
			return
		case job := <-q.waiting:
			q.run(ctx, job)
		}
	}
}

func (q *Queue) run(ctx context.Context, job Job) {
	err := job.Run(ctx)
	if ctx.Err() != nil {
		err = nil // cut short by the end of the program: no failure of the job
	}
	if err != nil {
		slog.Error("run a job", "kind", job.Kind, "key", job.Key, "err", err)
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	n := name{job.Kind, job.Key}
	q.open[n]--
	if q.open[n] > 0 {
		return // a newer job waits: the old failure is not of interest
	}
	delete(q.open, n)
	if err != nil {
		q.failed[n] = err
	}
}

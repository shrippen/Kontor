// Package jobs runs what the owner asks for in the background.
//
//	Add ─► queue (Limit) ─► Serve: one after the other ─► Run
//	 │                                                    │ fails
//	 └── Busy(kind, key), Stop(kind, key)                 └─► Err(kind, key)
//
// The queue lives in memory; see journal.go for what a restart keeps.
package jobs

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"

	"kontor/internal/model"
)

// Limit is how many jobs wait for the one that runs.
const Limit = 16

// ErrFull means Limit jobs wait already.
var ErrFull = model.Unavailable("the queue is full")

// Kind names what a job does; each block names its own.
type Kind string

// Job is one request: Key tells what it is for (a folder, a change).
type Job struct {
	Kind Kind
	Key  string
	Data []byte // what a Maker needs beside Key; nil: not kept over a restart
	Run  func(context.Context) error
}

// name is what Busy and Err are asked for.
type name struct {
	kind Kind
	key  string
}

// asked is a job that waits or runs, until Stop ends its ctx.
type asked struct {
	Job
	ctx  context.Context
	stop context.CancelFunc
	seq  int64 // of its row in the journal, 0: none
}

// Queue holds the jobs.
type Queue struct {
	wake    chan struct{} // something was added
	serving atomic.Bool
	changes atomic.Int64 // see Changes

	journal Journal // nil: nothing is kept; see Keep
	name    string  // of the queue in the journal
	makers  map[Kind]Maker
	failing func()          // nil: nobody asks; see OnFail
	after   <-chan struct{} // nil: nothing to wait for; see After
	// writing guards the journal. It is taken before mu, never under it, so
	// that Busy, Err and List do not wait for the disk.
	writing sync.Mutex

	mu      sync.Mutex        // guards what follows
	waiting []*asked          // in the order they were added
	running *asked            // the last one that began
	open    map[name][]*asked // the jobs that wait or run, oldest first
	failed  map[name]error    // the last failure, until a new job comes
	coming  int               // the places of jobs being written to the journal
}

// New returns an empty queue.
func New() *Queue {
	return &Queue{wake: make(chan struct{}, 1), makers: map[Kind]Maker{}, open: map[name][]*asked{}, failed: map[name]error{}}
}

// OnFail has fn called for each job that fails. Call it before Serve.
func (q *Queue) OnFail(fn func()) { q.failing = fn }

// After has the first job wait until ready is closed; what is asked for
// meanwhile is taken. Call it before Serve.
func (q *Queue) After(ready <-chan struct{}) { q.after = ready }

// Add queues a job and forgets the last failure of its kind and key. It
// waits for no job, only for the journal if it keeps this one.
func (q *Queue) Add(job Job) error {
	keep := q.keeps(job)
	if keep {
		q.writing.Lock()
		defer q.writing.Unlock()
	}
	if err := q.reserve(); err != nil {
		return err
	}

	// Kept before it counts: what was taken is not lost.
	var seq int64
	var err error
	if keep {
		seq, err = q.journal.Add(q.name, string(job.Kind), job.Key, job.Data)
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	q.coming--
	if err != nil {
		return err
	}
	q.queue(job, seq)
	return nil
}

// reserve holds a place in the queue.
func (q *Queue) reserve() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting)+q.coming >= Limit {
		return ErrFull
	}
	q.coming++
	return nil
}

// queue appends a job; mu is held.
func (q *Queue) queue(job Job, seq int64) {
	one := &asked{Job: job, seq: seq}
	one.ctx, one.stop = context.WithCancel(context.Background())
	q.waiting = append(q.waiting, one)
	q.changes.Add(1)
	select {
	case q.wake <- struct{}{}:
	default: // it is told already
	}

	n := name{job.Kind, job.Key}
	q.open[n] = append(q.open[n], one)
	delete(q.failed, n)
}

// Busy says whether a job of this kind and key waits or runs.
func (q *Queue) Busy(kind Kind, key string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.open[name{kind, key}]) > 0
}

// Stop ends the ctx of the job of this kind and key that runs, and those that
// wait never run: they are over at once. That is no failure.
func (q *Queue) Stop(kind Kind, key string) {
	q.writing.Lock()
	defer q.writing.Unlock()

	for _, seq := range q.cut(name{kind, key}) {
		q.drop(seq)
	}
}

// cut is Stop in memory; it returns the rows to drop.
func (q *Queue) cut(n name) (rows []int64) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.changes.Add(1)
	q.open[n] = slices.DeleteFunc(q.open[n], func(one *asked) bool {
		one.stop()
		if one.seq != 0 {
			rows = append(rows, one.seq)
			one.seq = 0
		}
		return one != q.running
	})
	q.waiting = slices.DeleteFunc(q.waiting, func(one *asked) bool { return one.ctx.Err() != nil })
	if len(q.open[n]) == 0 {
		delete(q.open, n)
	}
	return rows
}

// Err is why the last job of this kind and key failed, or nil.
func (q *Queue) Err(kind Kind, key string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.failed[name{kind, key}]
}

// Listed is a job that waits or runs.
type Listed struct {
	Kind    Kind
	Key     string
	Running bool
}

// List tells the job that runs, if any, and those that wait, in their order.
func (q *Queue) List() []Listed {
	q.mu.Lock()
	defer q.mu.Unlock()

	var out []Listed
	// running stays noted when its job is over: open says whether it is.
	if r := q.running; r != nil && slices.Contains(q.open[name{r.Kind, r.Key}], r) {
		out = append(out, Listed{Kind: r.Kind, Key: r.Key, Running: true})
	}
	for _, one := range q.waiting {
		out = append(out, Listed{Kind: one.Kind, Key: one.Key})
	}
	return out
}

// Serving says whether Serve runs: else what is added only waits.
func (q *Queue) Serving() bool { return q.serving.Load() }

// Changes is another number after each change of what Busy, Err and Serving say: for
// who remembers something that hangs on them.
func (q *Queue) Changes() int64 { return q.changes.Load() }

// Serve runs one job after the other until ctx ends. Call it once.
func (q *Queue) Serve(ctx context.Context) {
	q.serving.Store(true)
	q.changes.Add(1)
	defer q.serving.Store(false)

	if q.after != nil {
		select {
		case <-ctx.Done():
		case <-q.after:
		}
	}
	for ctx.Err() == nil {
		if job := q.next(); job != nil {
			q.run(ctx, job)
			continue
		}
		select {
		case <-ctx.Done():
		case <-q.wake:
		}
	}
}

// next takes the job that waits longest, or nil.
func (q *Queue) next() *asked {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) == 0 {
		return nil
	}
	q.running, q.waiting = q.waiting[0], q.waiting[1:]
	return q.running
}

func (q *Queue) run(serving context.Context, job *asked) {
	defer job.stop()
	ctx, cancel := context.WithCancel(serving)
	defer cancel()
	defer context.AfterFunc(job.ctx, cancel)()

	ending := q.try(serving, job)
	err := job.Run(ctx)
	// Cut short by the end of the program, it comes back with the next start.
	// Its row goes before it counts as over.
	if ended := ending(); err == nil || !ended {
		q.forget(job)
	}
	if ctx.Err() != nil || job.ctx.Err() != nil {
		err = nil // cut short by Stop or the end of the program: no failure of the job
	}
	if err != nil {
		slog.Error("run a job", "kind", job.Kind, "key", job.Key, "err", err)
	}
	if err != nil && q.failing != nil {
		q.failing()
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	q.changes.Add(1)
	n := name{job.Kind, job.Key}
	if q.open[n] = q.open[n][1:]; len(q.open[n]) > 0 {
		return // a newer job waits: the old failure is not of interest
	}
	delete(q.open, n)
	if err != nil {
		q.failed[n] = err
	}
}

package jobs

import (
	"context"
	"errors"
	"sync"
	"time"
)

// pageWait is how long a page waits for what is worked out for it.
const pageWait = 150 * time.Millisecond

// ErrCounting means the work is not done yet.
var ErrCounting = errors.New("the example is still worked out")

// Once is something a page shows that takes long to work out: worked out in a
// queue, and kept until something is written or asked for something else.
type Once[T any] struct {
	mu   sync.Mutex
	last *onceJob[T]
}

type onceJob[T any] struct {
	ask  string // what it was asked for; "" where there is only one thing
	beat int64
	done chan struct{}
	out  T
	err  error
}

// Get returns what work finds for ask; ErrCounting while that takes longer
// than a page may wait. beat changes with every write, see repos.Pulse. Without
// a queue nothing is kept, and every call works.
func (o *Once[T]) Get(queue *Queue, beat func() (int64, error), kind Kind, ask string, work func() (T, error)) (T, error) {
	var none T
	if queue == nil {
		return work()
	}
	now, err := beat()
	if err != nil {
		return none, err
	}

	o.mu.Lock()
	job := o.last
	if job == nil || job.ask != ask || job.beat != now {
		job = &onceJob[T]{ask: ask, beat: now, done: make(chan struct{})}
		run := func(context.Context) error {
			defer close(job.done)
			job.out, job.err = work()
			return job.err
		}
		queue.Stop(kind, "")
		if err := queue.Add(Job{Kind: kind, Run: run}); err != nil {
			o.mu.Unlock()
			return none, err
		}
		o.last = job
	}
	o.mu.Unlock()

	select {
	case <-job.done:
	case <-time.After(pageWait):
		return none, ErrCounting
	}
	if job.err != nil {
		o.drop(job) // the next page tries again
	}
	return job.out, job.err
}

func (o *Once[T]) drop(job *onceJob[T]) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last == job {
		o.last = nil
	}
}

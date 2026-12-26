package library

import (
	"context"
	"sync"
	"time"

	"kontor/internal/services/jobs"
)

// once is something that takes a look at many albums: worked out in the queue
// of the examples, and kept until something is written (see remembered).
type once[T any] struct {
	mu   sync.Mutex
	last *onceJob[T]
}

type onceJob[T any] struct {
	key  int64
	done chan struct{}
	out  T
	err  error
}

// get returns what work finds; ErrCounting while that takes longer than a page
// may wait.
func (o *once[T]) get(s *Service, kind jobs.Kind, work func() (T, error)) (T, error) {
	var none T
	if s.shown.queue == nil {
		return work()
	}
	beat, err := s.shown.beat()
	if err != nil {
		return none, err
	}

	o.mu.Lock()
	job := o.last
	if job == nil || job.key != beat {
		job = &onceJob[T]{key: beat, done: make(chan struct{})}
		run := func(context.Context) error {
			defer close(job.done)
			job.out, job.err = work()
			return job.err
		}
		s.shown.queue.Stop(kind, "")
		if err := s.shown.queue.Add(jobs.Job{Kind: kind, Run: run}); err != nil {
			o.mu.Unlock()
			return none, err
		}
		o.last = job
	}
	o.mu.Unlock()

	select {
	case <-job.done:
	case <-time.After(exampleWait):
		return none, ErrCounting
	}
	if job.err != nil {
		o.drop(job) // the next page tries again
	}
	return job.out, job.err
}

func (o *once[T]) drop(job *onceJob[T]) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last == job {
		o.last = nil
	}
}

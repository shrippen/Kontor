package library

import (
	"context"
	"errors"
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// exampleWait is how long a page waits for its example, which takes a look
// at every album.
const exampleWait = 150 * time.Millisecond

// ErrCounting means the example is still worked out.
var ErrCounting = errors.New("the example is still worked out")

// Example is one album of the catalogue under some path rules.
type Example struct {
	Folder, Artist, Title string // Folder is "" without an example
	Color                 string // of its cover; "" without one
	New                   string // the folder the rules want; Folder when it stays
	File                  string // the name of its first file then
	Clash                 bool   // New is taken: the album would stay
}

// askExample is the job that works the example out.
const askExample jobs.Kind = "example"

// remembered is the example last asked for; it holds until something is
// written.
type remembered struct {
	queue *jobs.Queue // nil: nothing is kept, and every page works it out

	mu   sync.Mutex
	beat func() (int64, error)
	last *exampleJob
}

type exampleJob struct {
	text string
	beat int64
	done chan struct{} // closed when out and err are there
	out  Example
	err  error
}

// UseJobs lets queue work the example out, and keep it until something is
// written, see repos.Pulse. Call it before use; the queue must run beside
// the pages, also while read-only, as it changes nothing.
func (s *Service) UseJobs(queue *jobs.Queue, beat func() (int64, error)) {
	s.shown.queue, s.shown.beat = queue, beat
}

// Example shows on one album what the rules in text do. It is that of Try,
// worked out once; ErrCounting while that takes longer than a page may.
func (s *Service) Example(text string) (Example, error) {
	if _, err := rulesOf(text); err != nil {
		return Example{}, err
	}
	if s.shown.queue == nil {
		trial, err := s.Try(text)
		return trial.Example, err
	}

	job, err := s.exampleJob(text)
	if err != nil {
		return Example{}, err
	}
	select {
	case <-job.done:
	case <-time.After(exampleWait):
		return Example{}, ErrCounting
	}
	if job.err != nil {
		s.shown.forget(job)
	}
	return job.out, job.err
}

// exampleJob returns the work on the example of text, queued if there is
// none for what is stored now. One queued for before is dropped.
func (s *Service) exampleJob(text string) (*exampleJob, error) {
	beat, err := s.shown.beat()
	if err != nil {
		return nil, err
	}

	s.shown.mu.Lock()
	defer s.shown.mu.Unlock()
	if job := s.shown.last; job != nil && job.text == text && job.beat == beat {
		return job, nil
	}

	job := &exampleJob{text: text, beat: beat, done: make(chan struct{})}
	run := func(context.Context) error {
		defer close(job.done)
		trial, err := s.Try(job.text)
		job.out, job.err = trial.Example, err
		return err
	}
	s.shown.queue.Stop(askExample, "")
	if err := s.shown.queue.Add(jobs.Job{Kind: askExample, Run: run}); err != nil {
		return nil, err
	}
	s.shown.last = job
	return job, nil
}

// forget drops a job that failed, so the next page tries again.
func (r *remembered) forget(job *exampleJob) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == job {
		r.last = nil
	}
}

// rank says how well an album serves as the example.
type rank int

const (
	unfit      rank = iota
	staysTaken      // the folder it wants is taken
	staysPut        // it is where it belongs
	moves           // it would move
	movesAnew       // and would not under today's rules
)

// pick chooses the album the example shows. One in a folder that is not all
// seen is none, as the maintenance leaves it alone.
func pick(firsts []first, thens []spot, listed []Move, users users, hidden model.ShutSet) Example {
	anew := map[string]bool{}
	for _, m := range listed {
		anew[m.Folder] = true
	}

	var out Example
	best := unfit
	for i, f := range firsts {
		to := thens[i]
		if to.dir == "" || hidden.Touches(f.folder) {
			continue
		}

		got := moves
		switch {
		case to.dir == f.folder:
			got = staysPut
		case users.clash(f.folder, to.dir) || hidden.Touches(to.dir):
			got = staysTaken
		case anew[f.folder]:
			got = movesAnew
		}
		if got > best {
			best, out = got, Example{Folder: f.folder, New: to.dir, File: to.file, Clash: got == staysTaken}
		}
	}
	return out
}

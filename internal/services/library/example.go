package library

import (
	"context"
	"errors"
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/services/jobs"
)

// exampleWait is how long a page waits for its example, which takes a look
// at every album.
const exampleWait = 150 * time.Millisecond

// ErrCounting means the example is still worked out.
var ErrCounting = errors.New("the example is still worked out")

// Example is an album of one kind under some path rules.
type Example struct {
	Kind                  model.ExampleKind
	Folder, Artist, Title string // Folder is "" for an invented album
	Color                 string // of its cover; "" without one
	New                   string // the folder the rules want; Folder when it stays; "" without a path
	File                  string // the name of its first file then
	Rule                  int    // the number of the rule that did it, from 1
	When                  string // its condition; "" without one
	Clash                 bool   // New is taken: the album would stay
}

// Idle is a rule that places no album.
type Idle struct {
	Rule int
	When string
	By   int // the earlier rule that always takes its place; 0: none of the albums fits
}

// Shown is how some path rules look on the library.
type Shown struct {
	Examples []Example // one of each model.ExampleKinds
	Idle     []Idle
	Counted  int // the albums Idle was told from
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
	out  Shown
	err  error
}

// UseJobs lets queue work the example out, and keep it until something is
// written, see repos.Pulse. Call it before use; the queue must run beside
// the pages, also while read-only, as it changes nothing.
func (s *Service) UseJobs(queue *jobs.Queue, beat func() (int64, error)) {
	s.shown.queue, s.shown.beat = queue, beat
}

// Shown shows by examples what the rules in text do. It is that of Try,
// worked out once; ErrCounting while that takes longer than a page may.
func (s *Service) Shown(text string) (Shown, error) {
	if _, err := rulesOf(text); err != nil {
		return Shown{}, err
	}
	if s.shown.queue == nil {
		trial, err := s.Try(text)
		return trial.Shown, err
	}

	job, err := s.exampleJob(text)
	if err != nil {
		return Shown{}, err
	}
	select {
	case <-job.done:
	case <-time.After(exampleWait):
		return Shown{}, ErrCounting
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
		job.out, job.err = trial.Shown, err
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

// examples picks of each kind the album taken in last; an invented one where
// there is none. One in a folder that is not all seen is none, as the
// maintenance leaves it alone.
func examples(rules *paths.Rules, sorted []first, thens []spot, among *paths.Catalogue, added map[string]int64, users users, hidden model.ShutSet) ([]Example, error) {
	latest := map[model.ExampleKind]int{} // kind → index in sorted
	for i, f := range sorted {
		if thens[i].dir == "" || hidden.Touches(f.folder) {
			continue
		}
		kind := paths.KindOf(f.tags)
		if at, ok := latest[kind]; !ok || added[f.folder] > added[sorted[at].folder] {
			latest[kind] = i
		}
	}

	out := make([]Example, 0, len(model.ExampleKinds))
	for _, kind := range model.ExampleKinds {
		i, ok := latest[kind]
		if !ok {
			made, err := invented(rules, kind, among)
			if err != nil {
				return nil, err
			}
			out = append(out, made)
			continue
		}

		folder, to := sorted[i].folder, thens[i]
		clash := to.dir != folder && (users.clash(folder, to.dir) || hidden.Touches(to.dir))
		out = append(out, Example{Kind: kind, Folder: folder, New: to.dir, File: to.file, Rule: to.rule, When: rules.Condition(to.rule), Clash: clash})
	}
	return out, nil
}

// invented is the example of a kind the library has no album of.
func invented(rules *paths.Rules, kind model.ExampleKind, among *paths.Catalogue) (Example, error) {
	tags := paths.Invented(kind)
	to, err := place(rules, first{name: "1.flac", tags: tags}, among)
	out := Example{Kind: kind, Title: tags[model.TagAlbum][0], Artist: tags[model.TagAlbumArtist][0], New: to.dir, File: to.file, Rule: to.rule}
	if to.rule > 0 {
		out.When = rules.Condition(to.rule)
	}
	return out, err
}

// idle lists the rules that place none of the albums, told by thens.
func idle(rules *paths.Rules, thens []spot) []Idle {
	used := map[int]bool{}
	for _, to := range thens {
		used[to.rule] = true
	}

	var out []Idle
	for n := 1; n <= rules.Count(); n++ {
		by := rules.ShadowedBy(n)
		if by == 0 && (used[n] || len(thens) == 0) {
			continue
		}
		out = append(out, Idle{Rule: n, When: rules.Condition(n), By: by})
	}
	return out
}

package jobs_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const queueName = "test"

// program is one run of the program on a database: its queue keeps in it and
// remembers what ran.
type program struct {
	*jobs.Queue
	journal *repos.Jobs
	ran     []string
	end     func()
}

// start wires a queue whose jobs note their key; those of a key "endless..."
// end only with the program.
func start(t *testing.T, d *sql.DB) *program {
	t.Helper()
	p := &program{Queue: jobs.New(), journal: repos.NewJobs(d), end: func() {}}
	p.Keep(queueName, p.journal)
	p.Resume(kind, func(key string, data []byte) (func(context.Context) error, error) {
		if string(data) != key {
			return nil, errors.New("unreadable")
		}
		return p.work(key), nil
	})
	return p
}

func (p *program) work(key string) func(context.Context) error {
	return func(ctx context.Context) error {
		p.ran = append(p.ran, key)
		if strings.HasPrefix(key, "endless") {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
}

func (p *program) ask(t *testing.T, key string) {
	t.Helper()
	if err := p.Add(jobs.Job{Kind: kind, Key: key, Data: []byte(key), Run: p.work(key)}); err != nil {
		t.Fatal(err)
	}
}

// serve restores and serves until p.end, or the test ends.
func (p *program) serve(t *testing.T) {
	t.Helper()
	if err := p.Restore(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Serve(ctx); close(done) }()
	p.end = func() { cancel(); <-done }
	t.Cleanup(p.end)
}

// rows are the keys and tries the journal holds.
func (p *program) rows(t *testing.T) (out []string) {
	t.Helper()
	stored, err := p.journal.List(queueName)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range stored {
		out = append(out, one.Key+" "+strconv.Itoa(one.Tries))
	}
	return out
}

func (p *program) over(t *testing.T, keys ...string) {
	t.Helper()
	until(t, func() bool { return !slices.ContainsFunc(keys, func(key string) bool { return p.Busy(kind, key) }) })
}

// The job that ran when the program ended and those that waited come back in
// their order, run and leave the journal.
func TestRestart(t *testing.T) {
	d := testkit.Database(t)
	first := start(t, d)
	first.serve(t)
	first.ask(t, "endless")
	first.ask(t, "b")
	first.ask(t, "a")
	until(t, func() bool { return slices.Equal(first.rows(t), []string{"endless 1", "b 0", "a 0"}) })
	first.end()
	if got := first.rows(t); !slices.Equal(got, []string{"endless 0", "b 0", "a 0"}) { // an orderly end is no failed try
		t.Fatalf("after the end: %q", got)
	}

	second := start(t, d)
	second.serve(t)
	until(t, func() bool { return slices.Equal(second.rows(t), []string{"endless 1", "b 0", "a 0"}) })
	second.Stop(kind, "endless")
	second.over(t, "endless", "b", "a")
	if want := []string{"endless", "b", "a"}; !slices.Equal(second.ran, want) {
		t.Errorf("ran %q, want %q", second.ran, want)
	}
	if got := second.rows(t); len(got) != 0 {
		t.Errorf("left: %q", got)
	}
}

// What is done, has failed or was stopped does not come back, nor what has no
// data.
func TestKeptNoMore(t *testing.T) {
	p := start(t, testkit.Database(t))
	p.ask(t, "stopped")
	p.ask(t, "done")
	if err := p.Add(jobs.Job{Kind: kind, Key: "failed", Data: []byte{}, Run: func(context.Context) error { return errors.New("no") }}); err != nil {
		t.Fatal(err)
	}
	add(t, p.Queue, "not kept", nothing)
	if got := p.rows(t); !slices.Equal(got, []string{"stopped 0", "done 0", "failed 0"}) {
		t.Fatalf("kept: %q", got)
	}

	p.Stop(kind, "stopped")
	if got := p.rows(t); !slices.Equal(got, []string{"done 0", "failed 0"}) {
		t.Errorf("after Stop: %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	p.over(t, "done", "failed", "not kept")
	if got := p.rows(t); len(got) != 0 {
		t.Errorf("left: %q", got)
	}
}

// A job that began three times and never ended, as the program broke down each
// time, is not started again.
func TestGivenUp(t *testing.T) {
	d := testkit.Database(t)
	p := start(t, d)
	p.ask(t, "endless")
	stored, err := p.journal.List(queueName)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := p.journal.Try(queueName, stored[0].Seq); err != nil {
			t.Fatal(err)
		}
	}

	p = start(t, d)
	p.serve(t)
	if err := p.Err(kind, "endless"); !errors.Is(err, jobs.ErrGivenUp) {
		t.Errorf("got %v, want ErrGivenUp", err)
	}
	if p.Busy(kind, "endless") || len(p.rows(t)) != 0 || len(p.ran) != 0 {
		t.Errorf("rows %q, ran %q", p.rows(t), p.ran)
	}
}

// A row nobody can make a job of is dropped.
func TestUnknownRow(t *testing.T) {
	p := start(t, testkit.Database(t))
	for _, row := range []struct{ kind, key, data string }{{"gone", "a", "a"}, {string(kind), "b", "garbled"}, {string(kind), "c", "c"}} {
		if _, err := p.journal.Add(queueName, row.kind, row.key, []byte(row.data)); err != nil {
			t.Fatal(err)
		}
	}
	p.serve(t)
	p.over(t, "c")
	if got := p.rows(t); len(got) != 0 || !slices.Equal(p.ran, []string{"c"}) {
		t.Errorf("rows %q, ran %q", got, p.ran)
	}
}

// Restore takes all, also more than the queue lets wait.
func TestRestoreOverLimit(t *testing.T) {
	p := start(t, testkit.Database(t))
	for i := range jobs.Limit + 2 {
		key := strconv.Itoa(i)
		if _, err := p.journal.Add(queueName, string(kind), key, []byte(key)); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Restore(); err != nil {
		t.Fatal(err)
	}
	if got := len(p.List()); got != jobs.Limit+2 {
		t.Errorf("%d wait", got)
	}
	if err := p.Add(jobs.Job{Kind: kind, Key: "more", Run: nothing}); !errors.Is(err, jobs.ErrFull) {
		t.Errorf("got %v, want ErrFull", err)
	}
}

// broken keeps nothing.
type broken struct{}

var errBroken = errors.New("disk full")

func (broken) Add(string, string, string, []byte) (int64, error) { return 0, errBroken }
func (broken) Try(string, int64) error                           { return errBroken }
func (broken) Untry(string, int64) error                         { return errBroken }
func (broken) Drop(string, int64) error                          { return errBroken }
func (broken) List(string) ([]model.StoredJob, error)            { return nil, errBroken }

// A job the journal cannot keep is not taken, and leaves its place free.
func TestJournalFails(t *testing.T) {
	q := jobs.New()
	q.Keep(queueName, broken{})
	for range jobs.Limit + 1 {
		if err := q.Add(jobs.Job{Kind: kind, Key: "a", Data: []byte{}, Run: nothing}); !errors.Is(err, errBroken) {
			t.Fatalf("got %v", err)
		}
	}
	if q.Busy(kind, "a") || len(q.List()) != 0 {
		t.Error("a refused job waits")
	}
	if err := q.Restore(); !errors.Is(err, errBroken) {
		t.Errorf("got %v", err)
	}
}

// Pages do not wait for the journal.
func TestSlowJournal(t *testing.T) {
	q := jobs.New()
	slow := &slowJournal{entered: make(chan struct{}), release: make(chan struct{})}
	q.Keep(queueName, slow)
	added := make(chan error, 1)
	go func() { added <- q.Add(jobs.Job{Kind: kind, Key: "a", Data: []byte{}, Run: nothing}) }()
	<-slow.entered

	q.Busy(kind, "a")
	q.List()
	_ = q.Err(kind, "a")
	add(t, q, "not kept", nothing)
	close(slow.release)
	if err := <-added; err != nil || !q.Busy(kind, "a") {
		t.Errorf("%v", err)
	}
}

type slowJournal struct {
	broken
	entered, release chan struct{}
}

func (s *slowJournal) Add(string, string, string, []byte) (int64, error) {
	close(s.entered)
	<-s.release
	return 1, nil
}

// An orderly end takes the try back as it begins: the program may not wait for
// a job that does not mind. One that still succeeds leaves no row.
func TestEndTakesTryBack(t *testing.T) {
	p := start(t, testkit.Database(t))
	release := make(chan struct{})
	deaf := func(context.Context) error { <-release; return nil }
	if err := p.Add(jobs.Job{Kind: kind, Key: "deaf", Data: []byte("deaf"), Run: deaf}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Serve(ctx); close(done) }()
	until(t, func() bool { return slices.Equal(p.rows(t), []string{"deaf 1"}) })

	cancel()
	until(t, func() bool { return slices.Equal(p.rows(t), []string{"deaf 0"}) })
	close(release)
	<-done
	if got := p.rows(t); len(got) != 0 {
		t.Errorf("left: %q", got)
	}
}

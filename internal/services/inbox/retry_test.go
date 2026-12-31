package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// alarms is a clock the test turns: what waits runs when its time is reached.
// ran is the time the machine was awake, by which timers go.
type alarms struct {
	mu   sync.Mutex
	time time.Time
	ran  time.Duration
	list []*alarm
}

type alarm struct {
	at   time.Duration
	run  func()
	over bool
}

func (c *alarms) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.time
}

func (c *alarms) after(wait time.Duration, run func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	one := &alarm{at: c.ran + wait, run: run}
	c.list = append(c.list, one)
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		one.over = true
	}
}

// sleep is a standby: the time of day moves, no timer does.
func (c *alarms) sleep(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.time = c.time.Add(by)
}

func (c *alarms) advance(by time.Duration) {
	c.mu.Lock()
	c.time, c.ran = c.time.Add(by), c.ran+by
	var due []func()
	for _, one := range c.list {
		if !one.over && one.at <= c.ran {
			one.over = true
			due = append(due, one.run)
		}
	}
	c.mu.Unlock()

	for _, run := range due {
		run()
	}
}

// retrying is a started program on the world: its queue runs, its clock is the
// test's.
type retrying struct {
	*Service
	w     *waitWorld
	clock *alarms
	end   func()
}

func (w *waitWorld) starting(t *testing.T, at time.Time) *retrying {
	t.Helper()
	s := w.rewired()
	testkit.Unpaced(w.mbClient)
	clock := &alarms{time: at}
	s.now, s.after = clock.now, clock.after
	must(t, s.queue.Restore())
	must(t, s.KeepRetries(repos.NewJobs(w.db)))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.queue.Serve(ctx); close(done) }()
	end := sync.OnceFunc(func() { cancel(); <-done })
	t.Cleanup(end)
	r := &retrying{Service: s, w: w, clock: clock, end: end}
	r.settle(t)
	return r
}

func (r *retrying) settle(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(restartWait); !r.queue.Serving() || len(r.queue.List()) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func (r *retrying) pass(t *testing.T, by time.Duration) {
	t.Helper()
	r.clock.advance(by)
	r.settle(t)
}

func (r *retrying) result(t *testing.T, folder string) Result {
	t.Helper()
	all, err := r.Results()
	must(t, err)
	for _, one := range all {
		if one.Folder == folder {
			return one
		}
	}
	return Result{}
}

// waits wants the folder to wait for this try, this long from now.
func (r *retrying) waits(t *testing.T, folder string, try int, in time.Duration) {
	t.Helper()
	got := r.result(t, folder)
	if got.Retry == nil {
		t.Fatalf("no retry, want %d: %q", try, got.Problem)
	}
	if want := (Retry{At: r.clock.now().Add(in), Try: try, Of: 3}); !got.Retry.At.Equal(want.At) || got.Retry.Try != want.Try || got.Retry.Of != want.Of {
		t.Fatalf("retry %+v, want %+v", *got.Retry, want)
	}
	if got.Stage() != model.StageWorking {
		t.Errorf("stage %v", got.Stage())
	}
}

func (r *retrying) planned(t *testing.T, folder string) model.Change {
	t.Helper()
	planned, err := r.changes.Planned(folder)
	must(t, err)
	return planned
}

// over wants nothing to wait for the folder, neither now nor after a restart.
func (r *retrying) over(t *testing.T, folder string) {
	t.Helper()
	if got := r.result(t, folder); got.Retry != nil {
		t.Errorf("still waits: %+v", *got.Retry)
	}
	rows, err := repos.NewJobs(r.w.db).List(retryQueue)
	must(t, err)
	if len(rows) != 0 {
		t.Errorf("kept: %s", rows[0].Data)
	}
}

const fog = "preview/Fog"

// failing is a world whose owner asked for a preview while MusicBrainz was busy.
func failing(t *testing.T) *retrying {
	t.Helper()
	r := fogWorld(t, fog, true).starting(t, time.Now())
	r.w.busy.Store(true)
	must(t, r.AskPreview(fog, foggy, prepare.PreviewAdd, ""))
	r.settle(t)
	r.waits(t, fog, 1, 5*time.Minute)
	return r
}

// Three tries after 5, 15 and 60 minutes, then the problem stays.
func TestRetryThrice(t *testing.T) {
	r := failing(t)

	r.pass(t, 5*time.Minute-time.Second)
	r.waits(t, fog, 1, time.Second)
	r.pass(t, time.Second)
	r.waits(t, fog, 2, 15*time.Minute)
	r.pass(t, 15*time.Minute)
	r.waits(t, fog, 3, time.Hour)
	r.pass(t, time.Hour)

	r.over(t, fog)
	got := r.result(t, fog)
	if got.Problem.Kind != model.ProblemPreview || !strings.Contains(got.Problem.Text, musicbrainz.ErrBusy.Error()) || got.Stage() != model.StageYours {
		t.Errorf("%q, stage %v", got.Problem, got.Stage())
	}
}

func TestRetrySucceeds(t *testing.T) {
	r := failing(t)
	r.pass(t, 5*time.Minute)
	r.waits(t, fog, 2, 15*time.Minute)

	r.w.busy.Store(false)
	r.pass(t, 15*time.Minute)

	r.over(t, fog)
	if r.planned(t, fog).ID == 0 || r.result(t, fog).Problem.Any() || r.w.audioIn(t) != 0 {
		t.Errorf("planned %d, problem %q", r.planned(t, fog).ID, r.result(t, fog).Problem)
	}
}

// The retried preview of an album in auto waits for the owner: no pass imports it.
func TestRetryImportsNothing(t *testing.T) {
	r := fogWorld(t, "auto/Fog", true).starting(t, time.Now())
	r.w.busy.Store(true)
	must(t, r.AskPreview("auto/Fog", foggy, prepare.PreviewAdd, ""))
	r.settle(t)
	must(t, r.Pass(context.Background(), quietNow(), AlsoImport))
	r.w.busy.Store(false)
	r.pass(t, 5*time.Minute)
	must(t, r.Pass(context.Background(), quietNow(), AlsoImport))

	if r.planned(t, "auto/Fog").ID == 0 || r.w.audioIn(t) != 0 {
		t.Errorf("planned %d, %d files in the library", r.planned(t, "auto/Fog").ID, r.w.audioIn(t))
	}
}

// The album replaced is the one chosen at the click.
func TestRetryReplaces(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	const old = "Ann/Old Fog"
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"One"},
		"TRACKNUMBER": {"1"}, "MUSICBRAINZ_ALBUMID": {foggy}}
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], old, "01.flac"), tags)
	must(t, repos.NewAlbums(w.db).Put([]model.Entry{{Album: model.Album{Folder: old, Artist: "Ann", Title: "Fog", ReleaseID: foggy},
		Tracks: []model.TrackRow{{Name: "01.flac", Track: model.Track{Tags: tags}}}}}))

	r := w.starting(t, time.Now())
	w.busy.Store(true)
	must(t, r.AskPreview("auto/Fog", foggy, prepare.PreviewReplace, old))
	r.settle(t)
	w.busy.Store(false)
	r.pass(t, 5*time.Minute)

	if got := r.planned(t, "auto/Fog"); got.Replaces != old {
		t.Errorf("replaces %q, problem %q", got.Replaces, r.result(t, "auto/Fog").Problem)
	}
}

// Whatever else happens to the folder ends the wait: MusicBrainz is not asked
// and no further preview is made.
func TestRetryEnds(t *testing.T) {
	cases := map[string]func(t *testing.T, r *retrying){
		"written to": func(t *testing.T, r *retrying) {
			testkit.Audio(t, filepath.Join(r.w.folders[model.RootInbox], fog, "02.flac"), model.Tags{"TITLE": {"Two"}})
		},
		"gone": func(t *testing.T, r *retrying) {
			must(t, os.RemoveAll(filepath.Join(r.w.folders[model.RootInbox], fog)))
			must(t, r.Pass(context.Background(), quietNow(), OnlySearch))
		},
		"another preview": func(t *testing.T, r *retrying) {
			must(t, r.AskPreview(fog, foggy, prepare.PreviewAdd, ""))
		},
		"a preview on the command line": func(t *testing.T, r *retrying) {
			_, err := r.Preview(context.Background(), fog, foggy, model.OriginOwner)
			must(t, err)
		},
		"searched again": func(t *testing.T, r *retrying) {
			_, _, err := r.AskSearches([]string{fog})
			must(t, err)
		},
		"searched by a pass": func(t *testing.T, r *retrying) {
			row := r.w.row(t, fog)
			row.Searched = row.Searched.Add(time.Second)
			must(t, r.matches.Set(row))
		},
		"imported": func(t *testing.T, r *retrying) {
			p, err := r.Preview(context.Background(), fog, foggy, model.OriginOwner)
			must(t, err)
			must(t, r.changes.Apply(p.Change.ID))
		},
		"moved": func(t *testing.T, r *retrying) {
			_, _, err := r.AskMoves([]string{fog}, "prepare")
			must(t, err)
		},
		"assigned by hand": func(t *testing.T, r *retrying) { must(t, r.reassigned(fog)) },
	}
	for name, happens := range cases {
		t.Run(name, func(t *testing.T) {
			r := failing(t)
			r.w.busy.Store(false)
			happens(t, r)
			r.settle(t)
			planned, searches := r.planned(t, fog).ID, r.w.searches

			r.pass(t, 5*time.Minute)

			r.over(t, fog)
			if got := r.planned(t, fog).ID; got != planned || r.w.searches != searches {
				t.Errorf("preview %d after %d, %d more requests", got, planned, r.w.searches-searches)
			}
			if r.result(t, fog).Dropped {
				t.Error("the row speaks of a request before a restart")
			}
		})
	}
}

// A click starts the count anew.
func TestRetryCountAnew(t *testing.T) {
	r := failing(t)
	r.pass(t, 5*time.Minute)
	r.waits(t, fog, 2, 15*time.Minute)

	must(t, r.AskPreview(fog, foggy, prepare.PreviewAdd, ""))
	r.settle(t)
	r.waits(t, fog, 1, 5*time.Minute)
}

// Other failures say something about the release: they are not tried again.
func TestRetryNotOthers(t *testing.T) {
	const gone = "99999999-3333-4444-5555-666666666666"
	for name, release := range map[string]string{"refused": foggy, "no tracks": gone} {
		t.Run(name, func(t *testing.T) {
			r := fogWorld(t, fog, true).starting(t, time.Now())
			r.w.refused = "/release/" + foggy
			must(t, r.AskPreview(fog, release, prepare.PreviewAdd, ""))
			r.settle(t)

			if !r.result(t, fog).Problem.Any() {
				t.Fatal("it did not fail")
			}
			r.over(t, fog)
		})
	}
}

// The wait, its count and its time outlive a restart; one that is over by then
// is done at once.
func TestRetryAfterRestart(t *testing.T) {
	r := failing(t)
	at := r.clock.now()
	r.end()

	next := r.w.starting(t, at.Add(time.Minute))
	next.waits(t, fog, 1, 4*time.Minute)
	next.end()

	late := r.w.starting(t, at.Add(time.Hour))
	late.pass(t, 0)
	late.waits(t, fog, 2, 15*time.Minute)
}

// A retry that waited in the queue at the end of the program keeps its count.
func TestRetryQueuedAtEnd(t *testing.T) {
	r := failing(t)
	r.end()
	r.clock.advance(5 * time.Minute)
	if !r.queue.Busy(askPreview, fog) {
		t.Fatal("not queued")
	}

	next := r.w.starting(t, r.clock.now())
	next.waits(t, fog, 2, 15*time.Minute)
}

// With the queue full the same try comes a minute later.
func TestRetryQueueFull(t *testing.T) {
	r := failing(t)
	defer r.fill(t)()

	r.clock.advance(5 * time.Minute)

	r.waits(t, fog, 1, time.Minute)
}

// spied is a journal that tells what is done with it.
type spied struct {
	jobs.Journal
	added   func(data []byte)
	dropped func()
}

func (j spied) Add(queue, kind, key string, data []byte) (int64, error) {
	if j.added != nil {
		j.added(data)
	}
	return j.Journal.Add(queue, kind, key, data)
}

func (j spied) Drop(queue string, seq int64) error {
	err := j.Journal.Drop(queue, seq)
	if j.dropped != nil {
		j.dropped()
	}
	return err
}

// A wait that is over while a click for the folder is being saved must not
// queue its preview behind the click: the older choice would be the newest
// preview.
func TestRetryDuringClick(t *testing.T) {
	r := failing(t)
	var mu sync.Mutex
	var tries []int
	due := make(chan struct{})
	saving := sync.OnceFunc(func() {
		go func() { r.clock.advance(5 * time.Minute); close(due) }()
		select {
		case <-due:
		case <-time.After(200 * time.Millisecond): // it waits for the click
		}
	})
	r.queue.Keep(keptQueue, spied{Journal: repos.NewJobs(r.w.db), added: func(data []byte) {
		var asked wish
		must(t, json.Unmarshal(data, &asked))
		mu.Lock()
		tries = append(tries, asked.Try)
		mu.Unlock()
		saving()
	}})
	r.w.busy.Store(false)

	must(t, r.AskPreview(fog, foggy, prepare.PreviewAdd, ""))
	<-due
	r.settle(t)

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(tries, []int{0}) {
		t.Errorf("queued, by try: %v, want the click alone", tries)
	}
}

// A click the full queue refuses leaves the wait as it was.
func TestRetryClickRefused(t *testing.T) {
	r := failing(t)
	defer r.fill(t)()

	if err := r.AskPreview(fog, foggy, prepare.PreviewAdd, ""); !errors.Is(err, ErrFull) {
		t.Fatalf("click: %v", err)
	}
	r.waits(t, fog, 1, 5*time.Minute)
}

// fill holds the worker and takes every place of the queue until the returned
// function is called.
func (r *retrying) fill(t *testing.T) (free func()) {
	t.Helper()
	release := r.hold(t)
	wait := make(chan struct{})
	hold := jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-wait; return nil }}
	var err error
	for err == nil {
		err = r.queue.Add(hold)
	}
	if !errors.Is(err, jobs.ErrFull) {
		t.Fatal(err)
	}
	return func() { close(wait); release() }
}

// hold keeps the worker busy until the returned function is called.
func (r *retrying) hold(t *testing.T) (free func()) {
	t.Helper()
	wait, held := make(chan struct{}), make(chan struct{})
	first := func(context.Context) error { close(held); <-wait; return nil }
	must(t, r.queue.Add(jobs.Job{Kind: "test.first", Run: first}))
	<-held // it left its place in the queue
	return func() { close(wait) }
}

var fogs = []string{fog, "preview/Haze", "preview/Mist"}

// failingAll is failing with three folders that wait.
func failingAll(t *testing.T) *retrying {
	t.Helper()
	w := fogWorld(t, fog, true)
	for _, folder := range fogs[1:] {
		testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], folder, "01.flac"),
			model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}, "TRACKNUMBER": {"1"}})
	}
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	r := w.starting(t, time.Now())
	w.busy.Store(true)
	for _, folder := range fogs {
		must(t, r.AskPreview(folder, foggy, prepare.PreviewAdd, ""))
		r.settle(t)
	}
	w.busy.Store(false)
	return r
}

// oneByOne wants one retry in the queue at a time, and each done in the end.
func (r *retrying) oneByOne(t *testing.T, by time.Duration) {
	t.Helper()
	free := r.hold(t)
	r.clock.advance(by)
	r.clock.advance(0)
	queued := 0
	for _, one := range r.queue.List() {
		if one.Kind == askPreview {
			queued++
		}
	}
	if queued != 1 {
		t.Errorf("%d retries in the queue", queued)
	}
	free()

	for range fogs {
		r.settle(t)
		r.clock.advance(0)
	}
	r.settle(t)
	for _, folder := range fogs {
		if r.planned(t, folder).ID == 0 {
			t.Errorf("no preview of %s", folder)
		}
	}
}

func TestRetryOneQueued(t *testing.T) {
	failingAll(t).oneByOne(t, 5*time.Minute)
}

func TestRetryOneQueuedLate(t *testing.T) {
	r := failingAll(t)
	r.end()
	r.w.starting(t, r.clock.now().Add(time.Hour)).oneByOne(t, 0)
}

// A retry the end of the program cuts short stays the one in the queue: the
// next does not join it.
func TestRetryCutByEnd(t *testing.T) {
	r := failingAll(t)
	asked, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	first := sync.OnceFunc(func() { close(asked); <-release })
	r.w.onSearch = first
	r.clock.advance(5 * time.Minute)
	<-asked

	r.end()
	r.clock.advance(0)

	rows, err := repos.NewJobs(r.w.db).List(retryQueue)
	must(t, err)
	if len(rows) != len(fogs)-1 {
		t.Errorf("%d waits, want %d", len(rows), len(fogs)-1)
	}
}

// release is the one the change was planned as.
func (r *retrying) release(t *testing.T, folder string) string {
	t.Helper()
	report, err := repos.NewChanges(r.w.db).Report(r.planned(t, folder).ID)
	must(t, err)
	if report == nil || report.Chosen == nil {
		return ""
	}
	return report.Chosen.ID
}

// chosenMeanwhile is the owner choosing twoDisc while the preview as foggy is at
// MusicBrainz, which fails it; his job then waits behind another until the
// returned function is called.
func chosenMeanwhile(t *testing.T) (r *retrying, free func()) {
	t.Helper()
	r = fogWorld(t, fog, true).starting(t, time.Now())
	asked, chosen := make(chan struct{}), make(chan struct{})
	first := sync.OnceFunc(func() { close(asked); <-chosen })
	r.w.onBusy = first
	r.w.busyAt.Store("/release/" + foggy)
	must(t, r.AskPreview(fog, foggy, prepare.PreviewAdd, ""))
	<-asked

	held, wait := make(chan struct{}), make(chan struct{})
	must(t, r.queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { close(held); <-wait; return nil }}))
	must(t, r.AskPreview(fog, twoDisc, prepare.PreviewAdd, ""))
	close(chosen)
	<-held // the first preview is over
	return r, func() { close(wait) }
}

// The youngest ask wins: a preview that fails while another is asked for the
// folder waits for nothing.
func TestRetryOutranked(t *testing.T) {
	r, free := chosenMeanwhile(t)
	r.w.busyAt.Store("")
	r.clock.advance(5 * time.Minute)
	free()
	r.settle(t)

	r.over(t, fog)
	if got := r.release(t, fog); got != twoDisc {
		t.Errorf("newest preview is of %q", got)
	}
}

func TestRetryOutrankedBusy(t *testing.T) {
	r, free := chosenMeanwhile(t)
	r.w.busy.Store(true)
	r.clock.advance(5 * time.Minute)
	free()
	r.settle(t)

	p := r.waitingRetry(fog)
	if p == nil || p.Release != twoDisc {
		t.Fatalf("waits for %+v", p)
	}
}

// The timer queues nothing for a folder whose ask is in the queue.
func TestRetryDueBehindAsk(t *testing.T) {
	r := failing(t)
	free := r.hold(t)
	defer free()
	must(t, r.queue.Add(jobs.Job{Kind: askPreview, Key: fog, Run: func(context.Context) error { return nil }}))

	r.clock.advance(5 * time.Minute)

	if n := r.previews(); n != 1 {
		t.Errorf("%d previews in the queue", n)
	}
	r.over(t, fog)
}

// previews counts the previews in the queue.
func (r *retrying) previews() (n int) {
	for _, one := range r.queue.List() {
		if one.Kind == askPreview {
			n++
		}
	}
	return n
}

// The program ends between saving a click and dropping the wait: at the next
// start both rows are there, and the click wins.
func TestRetryAndClickKept(t *testing.T) {
	for name, later := range map[string]time.Duration{"due": time.Hour, "not due": time.Minute} {
		t.Run(name, func(t *testing.T) {
			r := failing(t)
			r.end()
			click := r.w.rewired() // takes up no wait, so drops none
			must(t, click.queue.Restore())
			// Not served, so past the check of AskPreview.
			must(t, click.enqueue(ask{kind: askPreview, folder: fog, wish: wish{previewWish: previewWish{Release: twoDisc}}}))

			s, clock := r.w.rewired(), &alarms{time: r.clock.now().Add(later)}
			s.now, s.after = clock.now, clock.after
			must(t, s.queue.Restore())
			must(t, s.KeepRetries(repos.NewJobs(r.w.db)))
			clock.advance(0)

			next := &retrying{Service: s, w: r.w, clock: clock}
			if n := next.previews(); n != 1 {
				t.Errorf("%d previews in the queue", n)
			}
			next.over(t, fog)
		})
	}
}

// A wait that is over and yet not queued, as another retry goes first, is said
// to come soon.
func TestRetrySoon(t *testing.T) {
	r := failingAll(t)
	free := r.hold(t)
	defer free()
	r.clock.advance(5 * time.Minute)
	r.clock.advance(0)

	soon := 0
	for _, folder := range fogs {
		if got := r.result(t, folder).Retry; got != nil && got.Soon {
			soon++
		}
	}
	if soon != len(fogs)-1 {
		t.Errorf("%d folders come soon", soon)
	}
}

// The time shown is that of the wall clock, so the wait goes by it: after a
// standby it is over at the next look.
func TestRetryAfterStandby(t *testing.T) {
	r := failing(t)
	if at := r.result(t, fog).Retry.At; at != at.Round(0) {
		t.Error("the time still goes by the monotonic clock, which stands in a standby")
	}
	r.clock.sleep(time.Hour)
	r.pass(t, time.Minute)

	r.waits(t, fog, 2, 15*time.Minute)
}

// With the queue full the row of the wait is never gone.
func TestRetryFullKeepsRow(t *testing.T) {
	r := failing(t)
	r.end()
	next := r.w.starting(t, r.clock.now())
	rows := repos.NewJobs(r.w.db)
	// Set directly: taking the rows up again would drop them itself.
	next.backlog.journal = spied{Journal: rows, dropped: func() {
		left, err := rows.List(retryQueue)
		must(t, err)
		if len(left) == 0 {
			t.Error("the row was dropped before a new one stood")
		}
	}}
	defer next.fill(t)()

	next.clock.advance(5 * time.Minute)

	next.waits(t, fog, 1, time.Minute)
}

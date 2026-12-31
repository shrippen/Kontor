package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const parkedFog = "preview/Fog"

// held keeps the queue busy until release is called.
func (w *waitWorld) held(t *testing.T) (release func()) {
	t.Helper()
	busy, free := make(chan struct{}), make(chan struct{})
	must(t, w.queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { close(busy); <-free; return nil }}))
	<-busy
	return func() { close(free) }
}

// ordered is a parkWorld whose album has a preview an order can store.
func ordered(t *testing.T) (w *waitWorld, order func() error) {
	t.Helper()
	w = parkWorld(t)
	must(t, w.AskPreview(parkedFog, foggy, prepare.PreviewAdd, ""))
	w.settled(t)
	planned, err := w.changes.Planned(parkedFog)
	must(t, err)
	return w, func() error {
		taken, _, err := w.AskCleanStores([]Plan{{Folder: parkedFog, ID: planned.ID}})
		if err == nil && taken != 1 {
			err = errors.New("the order did not take the album")
		}
		return err
	}
}

func (w *waitWorld) trash() error {
	taken, _, err := w.AskTrash([]string{parkedFog})
	if err == nil && taken != 1 {
		err = errors.New("the trash did not take the album")
	}
	return err
}

// Of an order for all and an ask for one folder the newest wins, whether the
// older one waits for the inbox already or still in the queue.
func TestNewestBeatsOrder(t *testing.T) {
	for name, c := range map[string]struct {
		queued     bool // both are asked before the first has its turn
		orderFirst bool
	}{
		"parked order, then trash": {orderFirst: true},
		"parked trash, then order": {},
		"queued order, then trash": {queued: true, orderFirst: true},
		"queued trash, then order": {queued: true},
	} {
		t.Run(name, func(t *testing.T) {
			w, order := ordered(t)
			asks, stored := []func() error{w.trash, order}, 1
			if c.orderFirst {
				asks, stored = []func() error{order, w.trash}, 0
			}

			release := func() {}
			if c.queued {
				release = w.held(t)
			}
			back := w.loseMark(t)
			for _, ask := range asks {
				must(t, ask())
				if !c.queued {
					w.settled(t)
				}
			}
			release()
			w.settled(t)

			back()
			must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
			w.settled(t)
			_, err := os.Stat(filepath.Join(w.folders[model.RootInbox], parkedFog, "01.flac"))
			if w.audioIn(t) != stored || err == nil {
				t.Errorf("%d in the library, want %d; folder still there: %v", w.audioIn(t), stored, err == nil)
			}
		})
	}
}

// A folder that changed after the click is not what was asked for, also when
// the ask waits for the inbox meanwhile.
func TestParkedKeepsClickStamp(t *testing.T) {
	w := parkWorld(t)
	release := w.held(t)
	must(t, w.trash())
	more := filepath.Join(w.folders[model.RootInbox], parkedFog, "02.flac")
	testkit.Audio(t, more, model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann"}, "TITLE": {"Two"}})
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	back := w.loseMark(t)
	release()
	w.settled(t)

	back()
	must(t, w.Pass(context.Background(), quietNow(), OnlySearch))
	w.settled(t)
	if _, err := os.Stat(more); err != nil {
		t.Errorf("thrown away: %v", err)
	}
}

// broken is a journal that keeps nothing new.
type broken struct{ jobs.Journal }

func (broken) Add(string, string, string, []byte) (int64, error) { return 0, errors.New("disk full") }

func (w *waitWorld) waiting(t *testing.T) int {
	t.Helper()
	rows, err := repos.NewJobs(w.db).List(awayQueue)
	must(t, err)
	return len(rows)
}

// A row the queue does not take stays, and nothing counts as asked.
func TestUnqueuedRowStays(t *testing.T) {
	w := fogSearched(t, parkedFog, true)
	must(t, w.KeepRetries(repos.NewJobs(w.db)))
	w.queue.Keep("inbox", broken{repos.NewJobs(w.db)})
	serve(t, w)
	retry, err := json.Marshal(wish{Try: 1})
	must(t, err)
	order, err := plansData([]Plan{{Folder: "preview/Gale", ID: 1}})
	must(t, err)
	w.park(askPreview, parkedFog, retry)
	w.park(askStoreAll, "preview/Gale", order)

	w.resumeParked()
	if n := w.waiting(t); n != 2 {
		t.Errorf("%d rows left", n)
	}
	if w.orders.holds("preview/Gale") {
		t.Error("counts as ordered")
	}
	w.retries.mu.Lock()
	defer w.retries.mu.Unlock()
	if w.retries.queued != 0 {
		t.Error("a retry counts as queued")
	}
}

// The job that just failed may still be listed: its row stays.
func TestListedJobKeepsRow(t *testing.T) {
	w := parkWorld(t)
	release := w.held(t)
	defer release()
	must(t, w.queue.Add(jobs.Job{Kind: askMove, Key: parkedFog, Run: func(context.Context) error { return nil }}))
	w.park(askMove, parkedFog, []byte(`{"lane":"bootleg"}`))

	w.resumeParked()
	if n := w.waiting(t); n != 1 {
		t.Errorf("%d rows left", n)
	}
}

// A sure album in auto with an ask under way is left to that ask.
func TestAskHoldsImport(t *testing.T) {
	w := fogSearched(t, "auto/Fog", true)
	serve(t, w)
	release := w.held(t)
	defer release()
	_, _, err := w.AskTrash([]string{"auto/Fog"})
	must(t, err)

	must(t, w.Pass(context.Background(), quietNow(), AlsoImport))
	if w.audioIn(t) != 0 {
		t.Error("imported though it is to be thrown away")
	}
}

// The rows of orders come back as one order.
func TestOrderRowsComeBackAsOne(t *testing.T) {
	w := parkWorld(t)
	release := w.held(t)
	defer release()
	for i, folder := range []string{"preview/Gale", "preview/Hail"} {
		data, err := plansData([]Plan{{Folder: folder, ID: int64(i + 1)}})
		must(t, err)
		w.park(askStoreAll, folder, data)
	}

	w.resumeParked()
	if list := w.queue.List(); w.waiting(t) != 0 || len(list) != 2 || list[1].Kind != askStoreAll {
		t.Errorf("%d rows left, queue %+v", w.waiting(t), list)
	}
	if !w.orders.holds("preview/Gale") || !w.orders.holds("preview/Hail") {
		t.Error("an album is not ordered")
	}
}

// The program ended between saving a newer click and dropping what waited for
// the inbox: the start drops it, or it would run after the newer one.
func TestStartDropsOutdatedRow(t *testing.T) {
	w := parkWorld(t)
	release := w.held(t)
	defer release()
	must(t, w.queue.Add(jobs.Job{Kind: askPreview, Key: parkedFog, Run: func(context.Context) error { return nil }}))
	w.orders.begin([]Plan{{Folder: "preview/Gale", ID: 1}}, nil)
	for _, folder := range []string{parkedFog, "preview/Gale", "preview/Hail"} {
		w.park(askMove, folder, []byte(`{"lane":"bootleg"}`))
	}

	must(t, w.KeepRetries(repos.NewJobs(w.db)))
	if n := w.waiting(t); n != 1 || !w.isParked("preview/Hail") {
		t.Errorf("%d rows left, want that of Hail alone", n)
	}
}

// A retry that ends while another ask comes back is not brought back by the
// refusal of that ask: no other retry would start. Nor does the end of one
// count for another that is still in the queue.
func TestRefusedKeepsRetryEnded(t *testing.T) {
	for name, data := range map[string]string{"a move": `{}`, "another retry": `{"try":1}`} {
		w := parkWorld(t)
		w.retryQueued() // one runs
		_, refused, err := w.revive(askMove, "auto/Fog", []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		w.retryOver() // it ended
		if busy := w.retries.queued > 0; busy != (name == "another retry") {
			t.Errorf("%s: before the refusal a retry counts as queued: %v", name, busy)
		}
		refused()
		if w.retries.queued != 0 {
			t.Errorf("%s: a retry counts as queued", name)
		}
	}
}

// What waited for the end of a refused retry gets its timer.
func TestRefusedRetryWakes(t *testing.T) {
	w := parkWorld(t)
	clock := &alarms{time: time.Now()}
	w.now, w.after = clock.now, clock.after
	_, refused, err := w.revive(askPreview, "auto/Fog", []byte(`{"try":1}`))
	if err != nil {
		t.Fatal(err)
	}
	w.putBack("auto/Gale", &pending{Try: 1, At: clock.now().Add(time.Minute)})
	refused()

	w.retries.mu.Lock()
	defer w.retries.mu.Unlock()
	if w.retries.stop == nil {
		t.Error("no timer runs for the retry that waits")
	}
}

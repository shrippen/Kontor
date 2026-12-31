package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// keptAsks are the asks that outlive a restart. Not among them: what only
// prepares a page (askPair, askRecheck). All may be repeated.
var keptAsks = []jobs.Kind{askPreview, askStore, askMove, askTrash, askSplit, askSearch, askVoid}

// guardedAsks act on whatever lies under the folder's name: after a restart
// only if that is still what the owner saw. A store is bound to its preview, a
// search and a voiding harm no other album.
var guardedAsks = []jobs.Kind{askPreview, askMove, askTrash, askSplit}

// stamp is what a folder held when the owner clicked, as same compares it.
type stamp struct {
	Changed time.Time `json:"changed"`
	Files   int       `json:"files"`
	Bytes   int64     `json:"bytes"`
}

func stampOf(f model.Found) stamp { return stamp{f.Changed, f.Files, f.Bytes} }

// holds says whether the folder still holds what it held then.
func (at stamp) holds(f model.Found) bool {
	return same(model.Found{Changed: at.Changed, Files: at.Files, Bytes: at.Bytes}, f)
}

// previewWish is what a preview is asked with; a retry asks with it again.
type previewWish struct {
	Release string              `json:"release,omitempty"`
	Old     []byte              `json:"old,omitempty"` // of PreviewReplace and PreviewJoin: the album the owner saw
	Mode    prepare.PreviewMode `json:"mode,omitempty"`
}

// wish is what an ask wants beside its kind and folder, as the journal keeps
// it. Folder names are bytes: they need not be UTF-8.
type wish struct {
	previewWish
	Lane   string `json:"lane,omitempty"` // of askMove
	Seen   string `json:"seen,omitempty"` // of askSplit: Splitting.Seen
	Change int64  `json:"change,omitempty"`
	Since  *stamp `json:"since,omitempty"` // of a kept guardedAsks: the folder at the click; else nil
	Try    int    `json:"try,omitempty"`   // of askPreview: which retry this is; 0: the owner's click
}

// gaveUp says whether something asked for this folder was given up after
// restarts (jobs.ErrGivenUp); asking again clears it.
func (s *Service) gaveUp(folder string) bool {
	return slices.ContainsFunc(keptAsks, func(kind jobs.Kind) bool {
		return errors.Is(s.queue.Err(kind, folder), jobs.ErrGivenUp)
	})
}

// data is what the journal keeps of the ask; nil: nothing. since is what its
// folder holds now.
func (a ask) data(since *stamp) ([]byte, error) {
	if !slices.Contains(keptAsks, a.kind) {
		return nil, nil
	}
	// Only the kept copy has the stamp: an ask of this run goes without.
	w := a.wish
	w.Since = since
	return json.Marshal(w)
}

// runOf does the ask, asked now or before a restart.
func (s *Service) runOf(a ask) func(context.Context) error {
	return func(ctx context.Context) error {
		if a.Try > 0 {
			defer s.retried(ctx)
		}
		err := s.takeAsked(ctx, a)
		if errors.Is(err, change.ErrInbox) {
			s.parkAsk(a)
		}
		return err
	}
}

// revive makes the job of a kept ask anew: after a restart, or when the inbox is
// back. A retry counts as queued from now, before its job can end; refused takes
// that back if the queue does not take the job.
func (s *Service) revive(kind jobs.Kind, folder string, data []byte) (job jobs.Job, refused func(), err error) {
	var w wish
	if err := json.Unmarshal(data, &w); err != nil {
		return jobs.Job{}, nil, err
	}

	// Only what was set here is taken back: another retry may end meanwhile.
	refused = func() {}
	if w.Try > 0 {
		if !s.isQueued() {
			refused = func() { s.setQueued(false) }
		}
		s.setQueued(true)
	}
	job = jobs.Job{Kind: kind, Key: folder, Data: data, Run: s.runOf(ask{kind: kind, folder: folder, wish: w})}
	return job, refused, nil
}

// resumes tells the queue how the asks come back after a restart.
func (s *Service) resumes() {
	for _, kind := range keptAsks {
		s.queue.Resume(kind, func(folder string, data []byte) (func(context.Context) error, error) {
			job, _, err := s.revive(kind, folder, data)
			return job.Run, err
		})
	}
	s.queue.Resume(askStoreAll, s.resumeStores)
}

// clicked is the stamp of the ask's folder as searched, for guardedAsks. It
// reads only the database.
func (s *Service) clicked(a ask) (*stamp, error) {
	if !slices.Contains(guardedAsks, a.kind) {
		return nil, nil
	}
	f, err := s.known(a.folder)
	if err != nil {
		return nil, err
	}
	at := stampOf(f)
	return &at, nil
}

// replaced says whether a kept ask's folder holds another thing than at the
// click, and notes it for the page, unless it is a retry nobody waits for. A folder that is gone is not replaced.
func (s *Service) replaced(a ask, current map[string]model.Found) bool {
	unit, ok := current[a.folder]
	if a.Since == nil || !ok || a.Since.holds(unit) {
		return false
	}
	slog.Warn("kept ask dropped: the folder changed since the click", "folder", a.folder)
	if a.Try == 0 {
		s.dropped.Store(a.folder, true)
	}
	return true
}

// keptPlan is a Plan as the journal keeps it.
type keptPlan struct {
	Folder []byte `json:"folder"`
	ID     int64  `json:"id"`
}

func plansData(plans []Plan) ([]byte, error) {
	out := make([]keptPlan, len(plans))
	for i, p := range plans {
		out[i] = keptPlan{Folder: []byte(p.Folder), ID: p.ID}
	}
	return json.Marshal(out)
}

// storeAllRun stores the plans of an order, given now or before a restart.
func (s *Service) storeAllRun(plans []Plan) func(context.Context) error {
	return func(ctx context.Context) error {
		err := s.storeAll(ctx, plans)
		if errors.Is(err, change.ErrInbox) {
			// What it stored already is skipped when it comes back.
			s.parkOrder(plans)
		}
		return err
	}
}

// plansFrom reads what plansData wrote.
func plansFrom(data []byte) ([]Plan, error) {
	var stored []keptPlan
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, err
	}
	plans := make([]Plan, len(stored))
	for i, p := range stored {
		plans[i] = Plan{Folder: string(p.Folder), ID: p.ID}
	}
	return plans, nil
}

// reviveOrder has the albums of a kept order wait again, under one name.
func (s *Service) reviveOrder(plans []Plan) (name string, run func(context.Context) error) {
	return s.orders.begin(plans, nil), s.storeAllRun(plans)
}

// resumeStores is an order that comes back after a restart.
func (s *Service) resumeStores(_ string, data []byte) (func(context.Context) error, error) {
	plans, err := plansFrom(data)
	if err != nil {
		return nil, err
	}
	_, run := s.reviveOrder(plans)
	return run, nil
}

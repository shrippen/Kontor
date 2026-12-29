package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/model"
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

// wish is what is kept of an ask beside its kind and folder. Folder names are
// bytes: they need not be UTF-8.
type wish struct {
	Release string              `json:"release,omitempty"`
	Lane    string              `json:"lane,omitempty"`
	Seen    string              `json:"seen,omitempty"`
	Old     []byte              `json:"old,omitempty"`
	Change  int64               `json:"change,omitempty"`
	Mode    prepare.PreviewMode `json:"mode,omitempty"`
	Since   *stamp              `json:"since,omitempty"` // of guardedAsks
	Try     int                 `json:"try,omitempty"`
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
	return json.Marshal(wish{Release: a.release, Lane: a.lane, Seen: a.seen, Old: []byte(a.old), Change: a.change, Mode: a.mode, Since: since, Try: a.try})
}

// runOf does the ask, asked now or before a restart.
func (s *Service) runOf(a ask) func(context.Context) error {
	return func(ctx context.Context) error {
		if a.try > 0 {
			defer s.retried(ctx)
		}
		return s.takeAsked(ctx, a)
	}
}

// resumes tells the queue how the asks come back after a restart.
func (s *Service) resumes() {
	for _, kind := range keptAsks {
		s.queue.Resume(kind, func(folder string, data []byte) (func(context.Context) error, error) {
			var w wish
			if err := json.Unmarshal(data, &w); err != nil {
				return nil, err
			}
			if w.Try > 0 {
				s.setQueued(true)
			}
			return s.runOf(ask{kind: kind, folder: folder, release: w.Release, lane: w.Lane, seen: w.Seen, old: string(w.Old), change: w.Change, mode: w.Mode, since: w.Since, try: w.Try}), nil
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
	return &stamp{Changed: f.Changed, Files: f.Files, Bytes: f.Bytes}, nil
}

// replaced says whether a kept ask's folder holds another thing than at the
// click, and notes it for the page, unless it is a retry nobody waits for. A folder that is gone is not replaced.
func (s *Service) replaced(a ask, current map[string]model.Found) bool {
	unit, ok := current[a.folder]
	if a.since == nil || !ok || same(model.Found{Changed: a.since.Changed, Files: a.since.Files, Bytes: a.since.Bytes}, unit) {
		return false
	}
	slog.Warn("kept ask dropped: the folder changed since the click", "folder", a.folder)
	if a.try == 0 {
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
	return func(ctx context.Context) error { return s.storeAll(ctx, plans) }
}

// resumeStores is an order that comes back: its albums wait again.
func (s *Service) resumeStores(_ string, data []byte) (func(context.Context) error, error) {
	var stored []keptPlan
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, err
	}
	plans := make([]Plan, len(stored))
	for i, p := range stored {
		plans[i] = Plan{Folder: string(p.Folder), ID: p.ID}
	}
	s.orders.begin(plans, nil)
	return s.storeAllRun(plans), nil
}

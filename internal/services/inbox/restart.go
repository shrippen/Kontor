package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"kontor/internal/services/jobs"
	"kontor/internal/services/prepare"
)

// keptAsks are the asks that outlive a restart. Not among them: what only
// prepares a page (askPair, askRecheck), and askVoid, as a preview of an old
// choice is refused when it is stored (change.ErrReassigned).
var keptAsks = []jobs.Kind{askPreview, askStore, askMove, askTrash, askSplit, askSearch}

// wish is what is kept of an ask beside its kind and folder. Folder names are
// bytes: they need not be UTF-8.
type wish struct {
	Release string              `json:"release,omitempty"`
	Lane    string              `json:"lane,omitempty"`
	Seen    string              `json:"seen,omitempty"`
	Old     []byte              `json:"old,omitempty"`
	Change  int64               `json:"change,omitempty"`
	Mode    prepare.PreviewMode `json:"mode,omitempty"`
}

// gaveUp says whether something asked for this folder was given up after
// restarts (jobs.ErrGivenUp); asking again clears it.
func (s *Service) gaveUp(folder string) bool {
	return slices.ContainsFunc(keptAsks, func(kind jobs.Kind) bool {
		return errors.Is(s.queue.Err(kind, folder), jobs.ErrGivenUp)
	})
}

// wished is what is kept of the ask.
func (a ask) wished() wish {
	return wish{Release: a.release, Lane: a.lane, Seen: a.seen, Old: []byte(a.old), Change: a.change, Mode: a.mode}
}

// work does the ask of a kind, asked now or before a restart.
func (s *Service) askWork(kind jobs.Kind) jobs.Work[wish] {
	return func(folder string, w wish) func(context.Context) error {
		return s.runOf(ask{kind: kind, folder: folder, release: w.Release, lane: w.Lane, seen: w.Seen, old: string(w.Old), change: w.Change, mode: w.Mode})
	}
}

// runOf does the ask.
func (s *Service) runOf(a ask) func(context.Context) error {
	return func(ctx context.Context) error { return s.takeAsked(ctx, a) }
}

// resumes tells the queue how the asks come back after a restart.
func (s *Service) resumes() {
	for _, kind := range keptAsks {
		jobs.ResumeData(s.queue, kind, s.askWork(kind))
	}
	s.queue.Resume(askStoreAll, s.resumeStores)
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

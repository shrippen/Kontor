package inbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// One click stores all albums nothing is wrong with, as one job:
//
//	AskCleanStores ─► queue ─► storeAll ─► storeClean, one album after the other:
//	 checks them all            checks each once more, against the library as
//	 as the page shows them     it is then, also with the albums just stored
//
// What it leaves out is kept for the page, see LeftOut; a restart forgets that,
// not the job. A library that cannot be written ends it, as a pass.
const askStoreAll jobs.Kind = "inbox.storeall"

// orders is what jobs for all still have to store, and what they left out.
type orders struct {
	mu      sync.Mutex
	waiting map[string]int // folders, by the number of jobs that name them
	left    []string
	stale   map[string]int64 // previews a job found written past, by folder
	last    int              // the number of the last job
}

func (o *orders) holds(folder string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.waiting[folder] > 0
}

// begin names a job for these plans, forgets what earlier ones left out and
// keeps what is left out already.
func (o *orders) begin(plans []Plan, left []string) (name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.waiting == nil {
		o.waiting = map[string]int{}
	}
	if len(o.waiting) == 0 {
		o.left = nil
	}
	o.left = append(o.left, left...)
	for _, p := range plans {
		o.waiting[p.Folder]++
	}
	o.last++
	return strconv.Itoa(o.last)
}

func (o *orders) done(folder string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.waiting[folder]--; o.waiting[folder] <= 0 {
		delete(o.waiting, folder)
	}
}

func (o *orders) leave(folder string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.left = append(o.left, folder)
}

// write keeps that the folder was written to since this preview: the row says so
// without a look at the disk, until a new preview or search replaces it.
func (o *orders) write(folder string, preview int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stale == nil {
		o.stale = map[string]int64{}
	}
	o.stale[folder] = preview
}

func (o *orders) written(folder string, preview int64) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.stale[folder] == preview
}

// LeftOut are the folders the last orders for all did not store, as something
// speaks against them.
func (s *Service) LeftOut() []string {
	s.orders.mu.Lock()
	defer s.orders.mu.Unlock()
	return slices.Clone(s.orders.left)
}

// AskCleanStores queues one job that stores these previews, those the owner
// saw, for the albums nothing is wrong with; the others are skipped, counted
// and kept for LeftOut. A full queue takes none.
func (s *Service) AskCleanStores(plans []Plan) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	results, err := s.Results()
	if err != nil {
		return 0, 0, err
	}

	var kept []Plan
	var left []string
	named := map[string]bool{}
	for _, p := range plans {
		if named[p.Folder] {
			continue
		}
		named[p.Folder] = true
		i := slices.IndexFunc(results, func(r Result) bool { return r.Folder == p.Folder })
		if i < 0 || !clean(results[i], p.ID) {
			left = append(left, p.Folder)
			continue
		}
		kept = append(kept, p)
	}

	// An order is the newest ask for its folders; no job parks meanwhile.
	s.backlog.asking.Lock()
	defer s.backlog.asking.Unlock()

	name := s.orders.begin(kept, left)
	if len(kept) == 0 {
		return 0, len(left), nil
	}
	data, err := plansData(kept)
	if err == nil {
		err = s.queue.Add(jobs.Job{Kind: askStoreAll, Key: name, Data: data, Run: s.storeAllRun(kept)})
	}
	if err != nil {
		for _, p := range kept {
			s.orders.done(p.Folder)
		}
	}
	if errors.Is(err, jobs.ErrFull) {
		s.fulls.Add(1)
		return 0, len(kept) + len(left), nil
	}
	if err == nil {
		for _, p := range kept {
			s.unpark(p.Folder)
		}
	}
	return len(kept), len(left), err
}

// clean says whether the preview id of the row may be stored unasked.
func clean(r Result, id int64) bool {
	return r.Askable && id != 0 && r.Seen() == id && r.AtOnce()
}

// storeAll stores one album after the other. What fails on an album leaves
// that one out; ctx ending and a library that cannot be written end the job.
func (s *Service) storeAll(ctx context.Context, plans []Plan) (err error) {
	for _, p := range plans {
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = s.storeClean(ctx, p)
		}
		s.orders.done(p.Folder)
	}
	return err
}

// storeClean stores the preview of one album, if nothing speaks against it now.
func (s *Service) storeClean(ctx context.Context, p Plan) error {
	s.storing.Lock()
	defer s.storing.Unlock()

	// A job repeated after a restart: what it stored is done.
	done, err := s.changes.Get(p.ID)
	if err != nil && !errors.Is(err, repos.ErrNoChange) {
		return err
	}
	if done.State == model.StateApplied {
		return nil
	}

	f, err := s.known(p.Folder)
	if errors.Is(err, ErrNoFolder) {
		return nil // gone meanwhile
	}
	if err != nil {
		return err
	}
	ok, err := s.stillClean(ctx, f, p.ID)
	if err != nil {
		return err
	}
	if !ok {
		slog.Warn("album left out of the order", "folder", f.Folder)
		s.orders.leave(f.Folder)
		return nil
	}

	s.importing.Store(&f.Folder)
	defer s.importing.Store(nil)
	if err := s.storeLocked(ctx, f, p.ID); err != nil {
		return err
	}

	// A failure on the album is kept with its search.
	after, err := s.known(f.Folder)
	if err == nil && after.Problem.Any() {
		s.orders.leave(f.Folder)
	}
	if errors.Is(err, ErrNoFolder) {
		return nil
	}
	return err
}

// stillClean says whether the folder still holds what was searched and nothing
// speaks against its preview now.
func (s *Service) stillClean(ctx context.Context, f model.Found, id int64) (bool, error) {
	current, err := s.holding(ctx)
	if err != nil {
		return false, err
	}
	if unit, there := current[f.Folder]; !there || !same(f, unit) {
		s.orders.write(f.Folder, id)
		return false, nil
	}

	// Searched before the albums were kept: they come from the files (E-12).
	if f.Albums == nil {
		if f.Albums, err = s.prep.AlbumsOf(f.Folder); err != nil {
			return false, s.outcome(ctx, f, workImport, err, retryLater)
		}
		if err := s.matches.Set(f); err != nil {
			return false, err
		}
	}

	rows, err := s.resultsOf(map[string]model.Found{f.Folder: f})
	if err != nil || len(rows) != 1 {
		return false, err
	}
	return clean(rows[0], id), nil
}

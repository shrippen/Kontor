package inbox

import (
	"cmp"
	"encoding/json"
	"log/slog"
	"slices"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// An ask whose turn came while the inbox was away waits for it, as a row of the
// journal, also over a restart:
//
//	job fails, no inbox ─► row "away" ─► a pass finds the inbox ─► queue
//
// A row is for one folder, its key, and a folder has one: the newest ask. An
// order for all clean ones waits as a row per album, which come back as one
// order.
const awayQueue = "away"

// park keeps a job for the return of the inbox, instead of what waited for the
// folder.
func (s *Service) park(kind jobs.Kind, folder string, data []byte) {
	journal := s.journalOfRetries()
	if journal == nil {
		return
	}
	s.unpark(folder)
	if _, err := journal.Add(awayQueue, string(kind), folder, data); err != nil {
		slog.Warn("keep a job for the inbox", "kind", kind, "key", folder, "err", err)
	}
}

// parkAsk is park for an ask of one folder, unless a newer one waits.
func (s *Service) parkAsk(a ask) {
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()
	if s.asksFor(a.folder) > 1 { // one is the job that failed
		return
	}

	// The stamp of the click, not of now: a folder changed meanwhile is dropped.
	data, err := a.data(cmp.Or(a.Since, a.at))
	if err != nil || data == nil {
		return // not kept over a restart either
	}
	s.park(a.kind, a.folder, data)
}

// parkOrder is park for the albums of an order, but for the folders a newer ask
// waits for.
func (s *Service) parkOrder(plans []Plan) {
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()

	for _, p := range plans {
		if s.asksFor(p.Folder) > 0 {
			continue
		}
		data, err := plansData([]Plan{p})
		if err != nil {
			slog.Warn("keep a job for the inbox", "key", p.Folder, "err", err)
			continue
		}
		s.park(askStoreAll, p.Folder, data)
	}
}

// parked are the rows that wait for the inbox.
func (s *Service) parked() []model.StoredJob {
	journal := s.journalOfRetries()
	if journal == nil {
		return nil
	}
	rows, err := journal.List(awayQueue)
	if err != nil {
		slog.Warn("list the jobs that wait for the inbox", "err", err)
	}
	return rows
}

// isParked says whether something waits for the inbox for this folder.
func (s *Service) isParked(folder string) bool {
	return slices.ContainsFunc(s.parked(), func(row model.StoredJob) bool { return row.Key == folder })
}

// unpark forgets what waits for this folder.
func (s *Service) unpark(folder string) {
	for _, row := range s.parked() {
		if row.Key == folder {
			s.dropParked(row.Seq)
		}
	}
}

func (s *Service) dropParked(seq int64) {
	if err := s.journalOfRetries().Drop(awayQueue, seq); err != nil {
		slog.Warn("forget a job that waited for the inbox", "err", err)
	}
}

// resumeParked queues what waited, once the inbox is back. A row the queue does
// not take stays for the next pass.
func (s *Service) resumeParked() {
	if !s.Writes() {
		return
	}
	s.retries.asking.Lock()
	defer s.retries.asking.Unlock()

	var order []Plan
	var ordered []int64
	for _, row := range s.parked() {
		// The job that just failed may still be listed. What outdates a row has
		// removed it itself.
		if s.asksFor(row.Key) > 0 {
			continue
		}
		if jobs.Kind(row.Kind) != askStoreAll {
			s.requeue(row)
			continue
		}
		plans, err := plansFrom(row.Data)
		if err != nil {
			slog.Warn("a job that waited for the inbox is dropped", "key", row.Key, "err", err)
			s.dropParked(row.Seq)
			continue
		}
		order, ordered = append(order, plans...), append(ordered, row.Seq)
	}
	s.requeueOrder(order, ordered)
}

// requeue queues the ask of a row.
func (s *Service) requeue(row model.StoredJob) {
	var w wish
	if err := json.Unmarshal(row.Data, &w); err != nil {
		slog.Warn("a job that waited for the inbox is dropped", "key", row.Key, "err", err)
		s.dropParked(row.Seq)
		return
	}

	// A retry counts before its job can end.
	was := s.isQueued()
	if w.Try > 0 {
		s.setQueued(true)
	}
	a := ask{kind: jobs.Kind(row.Kind), folder: row.Key, wish: w}
	if err := s.queue.Add(jobs.Job{Kind: a.kind, Key: a.folder, Data: row.Data, Run: s.runOf(a)}); err != nil {
		s.setQueued(was)
		slog.Warn("queue a job that waited for the inbox", "kind", a.kind, "key", a.folder, "err", err)
		return
	}
	s.dropParked(row.Seq)
}

// requeueOrder queues the albums of all rows of orders as one.
func (s *Service) requeueOrder(plans []Plan, rows []int64) {
	if len(plans) == 0 {
		return
	}
	data, err := plansData(plans)
	if err == nil {
		name := s.orders.begin(plans, nil)
		err = s.queue.Add(jobs.Job{Kind: askStoreAll, Key: name, Data: data, Run: s.storeAllRun(plans)})
		if err != nil {
			for _, p := range plans {
				s.orders.done(p.Folder)
			}
		}
	}
	if err != nil {
		slog.Warn("queue an order that waited for the inbox", "err", err)
		return
	}
	for _, seq := range rows {
		s.dropParked(seq)
	}
}

// unparkAsked forgets at the start what a newer ask outdates: the program ended
// between saving that and dropping the row.
func (s *Service) unparkAsked() {
	for _, row := range s.parked() {
		if s.asksFor(row.Key) > 0 {
			s.dropParked(row.Seq)
		}
	}
}

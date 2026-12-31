package main

// Here is the table of the queues: restoring, serving and listing go by it.

import (
	"context"
	"log/slog"

	"kontor/internal/repos"
	"kontor/internal/services/jobs"
)

// The names of the queues that outlive a restart, in the journal.
const (
	changesQueue  = "changes"
	followsQueue  = "follows"
	runsQueue     = "runs"
	measuresQueue = "measures"
	wordsQueue    = "words"
	sweepsQueue   = "sweeps"
	joinsQueue    = "joins"
	fixesQueue    = "fixes"
	checksQueue   = "checks"
)

// serving says when a queue is served.
type serving int

const (
	servedAlways   serving = iota // also while read-only: it changes no music
	servedWritable                // not while read-only
	servedByOwner                 // always, by the run of its service
)

// beginning says when the first job of a queue may run.
type beginning int

const (
	atOnce beginning = iota
	// afterRepair is for jobs that come back and ask what was done before.
	afterRepair
)

// queueRow is one queue of the program.
type queueRow struct {
	queue  *jobs.Queue
	name   string // in the journal; empty: nothing is kept
	served serving
	begins beginning
}

// queueTable has a row for each queue of the program.
func (a *app) queueTable() []queueRow {
	return []queueRow{
		// What the owner asks for on the pages (store, move, undo).
		{a.queue, changesQueue, servedWritable, afterRepair},
		// The example of the path rules changes nothing and has its own
		// queue, so no music waits for it.
		{a.examples, "", servedAlways, atOnce},
		{a.words, wordsQueue, servedAlways, atOnce},
		{a.sweeps, sweepsQueue, servedAlways, atOnce},
		{a.runs, runsQueue, servedWritable, afterRepair},
		{a.pictureLooks, "", servedAlways, atOnce},
		// Joining takes long, so the audiobooks have queues of their own.
		{a.joins, joinsQueue, servedWritable, atOnce},
		{a.asks, "", servedWritable, atOnce},
		{a.fixes, fixesQueue, servedWritable, atOnce},
		// The looks around the books and the check of the originals change
		// nothing.
		{a.looks, "", servedAlways, atOnce},
		{a.checks, checksQueue, servedAlways, atOnce},
		{a.measures, measuresQueue, servedWritable, afterRepair},
		{a.follows, followsQueue, servedByOwner, atOnce}, // by artists.Run
		{a.trashLooks, "", servedAlways, atOnce},
		{a.searches, "", servedAlways, atOnce},
		{a.concertAsks, "", servedAlways, atOnce},
		{a.volumeAsks, "", servedAlways, atOnce},
	}
}

// queues are all that run what was asked for.
func (a *app) queues() []*jobs.Queue {
	var out []*jobs.Queue
	for _, row := range a.queueTable() {
		out = append(out, row.queue)
	}
	return out
}

// restoreJobs has the owner's requests kept from now on and queues those a
// restart cut off. Call it before anything is served. Read-only, the queues
// that write are not served: their jobs stay as they are.
func (a *app) restoreJobs() {
	journal := repos.NewJobs(a.db)
	for _, row := range a.queueTable() {
		if row.name == "" || row.served == servedWritable && a.set.ReadOnly {
			continue
		}
		row.queue.Keep(row.name, journal)
		if err := row.queue.Restore(); err != nil {
			slog.Error("restore the jobs", "queue", row.name, "err", err)
		}
	}
	if a.set.ReadOnly {
		return
	}
	if err := a.inbox.KeepRetries(journal); err != nil {
		slog.Error("restore the waiting previews", "err", err)
	}
}

// serveQueues starts what does the jobs, one after the other in each queue;
// the server waits for it when it stops.
func (a *app) serveQueues(ctx context.Context) {
	for _, row := range a.queueTable() {
		if row.served == servedByOwner || row.served == servedWritable && a.set.ReadOnly {
			continue
		}
		if row.begins == afterRepair {
			row.queue.After(a.repaired)
		}
		a.start(ctx, row.queue.Serve)
	}
}

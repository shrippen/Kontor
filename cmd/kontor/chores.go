package main

// The runs Kontor does by itself say here when they are at work, for the sign
// in the header of the pages:
//
//	done := a.chores.begin(model.ChoreSound) ─► work ─► done()
//
// Never around the wait for the next run.

import (
	"maps"
	"slices"
	"sync"
	"time"

	"kontor/internal/model"
)

// shortChore is what a run takes before it shows: many only look whether
// there is something to do, over and over.
const shortChore = time.Second

// chores notes what is at work; the zero value shows each at once.
type chores struct {
	hold time.Duration // see shortChore

	mu   sync.Mutex
	next int
	at   map[int]chore
}

type chore struct {
	kind  model.Chore
	since time.Time
}

// begin notes a run; done ends it.
func (c *chores) begin(kind model.Chore) (done func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at == nil {
		c.at = map[int]chore{}
	}
	c.next++
	id := c.next
	c.at[id] = chore{kind, time.Now()}

	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.at, id)
	}
}

// of is begin for a service that is told of one kind.
func (c *chores) of(kind model.Chore) func() (done func()) {
	return func() func() { return c.begin(kind) }
}

// list names the kinds at work, each once, in the order of model.Chores.
func (c *chores) list() (out []model.Chore) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, kind := range model.Chores {
		working := func(one chore) bool { return one.kind == kind && time.Since(one.since) >= c.hold }
		if slices.ContainsFunc(slices.Collect(maps.Values(c.at)), working) {
			out = append(out, kind)
		}
	}
	return out
}

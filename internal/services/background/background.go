// Package background runs work beside its caller and ends it with the program:
//
//	Use(ctx) ─► Start(work) … Start(work) ─► End: nothing starts, all have ended
package background

import (
	"context"
	"sync"
)

// Group is the work beside one service; the zero value is ready.
type Group struct {
	wg sync.WaitGroup

	mu    sync.Mutex // guards all below
	ctx   context.Context
	ended bool
}

// Use has work that starts from now on end with ctx.
func (g *Group) Use(ctx context.Context) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ctx = ctx
}

// Start runs work beside the caller; after End it does nothing.
func (g *Group) Start(work func(context.Context)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended {
		return
	}
	// Before Use, nothing ends the work.
	ctx := g.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	g.wg.Go(func() { work(ctx) })
}

// End lets no more work start and returns once none is left. It does not cancel:
// the ctx of Use does.
func (g *Group) End() {
	g.mu.Lock()
	g.ended = true
	g.mu.Unlock()
	g.wg.Wait()
}

// Serve is Use, and End once ctx has ended.
func (g *Group) Serve(ctx context.Context) {
	g.Use(ctx)
	<-ctx.Done()
	g.End()
}

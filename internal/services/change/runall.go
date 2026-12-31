package change

import (
	"context"
	"errors"
)

// Piece is one thing of a run over many albums or books, a change of its own.
type Piece struct {
	Library *Service // what it writes to
	Do      func(context.Context) error
	Count   func(error) // told how it went, but not if it ended the run
}

// EndsRun is a failure that is not of the one thing a run is at: it ends the run.
type EndsRun struct{ Err error }

func (e EndsRun) Error() string { return e.Err.Error() }

// Unwrap returns the failure itself.
func (e EndsRun) Unwrap() error { return e.Err }

// RunAll does one piece after the other. What fails for one does not hold up
// the others, unless it is an EndsRun or nothing of the library can be written:
// that ends the run and is returned. A run that is stopped returns nil.
//
//	stopped? ─► writable? ─► Do ─► stopped in it? ─► ends the run? ─► Count
func RunAll(ctx context.Context, pieces []Piece) error {
	for _, one := range pieces {
		if ctx.Err() != nil {
			return nil
		}
		// Before the change is stored: it would stay planned for ever.
		if err := one.Library.Writable(); err != nil {
			return err
		}
		err := one.Do(ctx)
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return nil // stopped before anything was done to it
		}
		if _, ends := errors.AsType[EndsRun](err); ends || Unwritable(err) {
			return err
		}
		one.Count(err)
	}
	return nil
}

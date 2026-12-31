package change_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/services/change"
)

// A failure of one piece is counted and holds up no other; one of the whole
// library ends the run. A piece that was stopped is not told as left out.
func TestRunAll(t *testing.T) {
	broken := errors.New("broken")
	for name, c := range map[string]struct {
		second  error // of three pieces
		stop    bool  // the second is stopped
		counted []error
		ends    error
	}{
		"one fails":           {second: broken, counted: []error{nil, broken, nil}},
		"ends the run":        {second: change.EndsRun{Err: broken}, counted: []error{nil}, ends: broken},
		"read only":           {second: apply.ErrReadOnly, counted: []error{nil}, ends: apply.ErrReadOnly},
		"stopped in it":       {second: context.Canceled, stop: true, counted: []error{nil}},
		"done, then stopped":  {stop: true, counted: []error{nil, nil}},
		"failed, and stopped": {second: broken, stop: true, counted: []error{nil, broken}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var counted []error
			count := func(err error) { counted = append(counted, err) }
			well := change.Piece{Library: w.good(), Do: func(context.Context) error { return nil }, Count: count}
			second := change.Piece{Library: w.good(), Count: count, Do: func(context.Context) error {
				if c.stop {
					cancel()
				}
				return c.second
			}}

			err := change.RunAll(ctx, []change.Piece{well, second, well})
			if !errors.Is(err, c.ends) || !slices.Equal(counted, c.counted) {
				t.Errorf("ended by %v, counted %v", err, counted)
			}
		})
	}
}

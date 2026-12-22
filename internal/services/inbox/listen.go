package inbox

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/keyfinder"
	"kontor/internal/plan"
)

// measuredAtOnce is how many files are decoded at the same time.
const measuredAtOnce = 4

// listen adds to the wishes all that the sound of the files tells, then the
// genres, which Last.fm tells.
func (s *Service) listen(ctx context.Context, wishes []plan.Wish, gains plan.Gains, fresh freshness) error {
	if err := s.louden(ctx, wishes, gains); err != nil {
		return err
	}
	if err := s.describe(ctx, wishes); err != nil {
		return err
	}
	return s.classify(ctx, wishes, fresh)
}

// each calls fn for the file of every wish, a few at once. The first failure
// stops the others.
func (s *Service) each(ctx context.Context, wishes []plan.Wish, fn func(ctx context.Context, i int, file string) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	free := make(chan struct{}, measuredAtOnce)
	var running sync.WaitGroup
	for i, wish := range wishes {
		file, err := s.folders.Abs(wish.Track.Place)
		if err != nil {
			cancel(err)
			break
		}
		free <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		running.Go(func() {
			defer func() { <-free }()
			if err := fn(ctx, i, file); err != nil {
				cancel(failedTool(fmt.Errorf("listen to %s: %w", wish.Track.Place, err)))
			}
		})
	}
	running.Wait()
	return context.Cause(ctx)
}

// failedTool marks a failure that is about the program, not the file.
func failedTool(err error) error {
	for _, outside := range []error{ffmpeg.ErrStopped, ffmpeg.ErrMissing, keyfinder.ErrStopped, keyfinder.ErrMissing} {
		if errors.Is(err, outside) {
			return &outsideError{err}
		}
	}
	return err
}

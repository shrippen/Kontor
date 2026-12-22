package inbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/drivers/keyfinder"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Meter decodes an audio file once and tells its loudness.
type Meter interface {
	Measure(ctx context.Context, file string) (model.Loudness, error)
}

// measuredAtOnce is how many files are decoded at the same time.
const measuredAtOnce = 4

// UseMeter has every import measure its tracks (E-17). Call it before
// the first preview.
func (s *Service) UseMeter(meter Meter) { s.meter = meter }

// louden adds the loudness tags to the wishes, as the owner's rules allow.
func (s *Service) louden(ctx context.Context, wishes []plan.Wish, gains plan.Gains) error {
	if s.meter == nil {
		return nil
	}
	measured, err := s.measure(ctx, wishes)
	if err != nil {
		return err
	}

	tracks := make([]model.Track, len(wishes))
	for i, wish := range wishes {
		tracks[i] = wish.Track
		if measured[i].Unknown {
			slog.Warn("no loudness: ffmpeg cannot decode the file", "file", wish.Track.Place)
		}
	}
	for i, tags := range plan.Loudness(tracks, measured, s.rules.Target, gains) {
		maps.Copy(wishes[i].Tags, s.rules.Tags.Only(tracks[i].Tags, tags))
	}
	return nil
}

// measure measures the files of the wishes.
func (s *Service) measure(ctx context.Context, wishes []plan.Wish) ([]model.Loudness, error) {
	out := make([]model.Loudness, len(wishes))
	err := s.each(ctx, wishes, func(ctx context.Context, i int, file string) error {
		measured, err := s.meter.Measure(ctx, file)
		out[i] = measured
		return err
	})
	return out, err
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
				cancel(failedTool(fmt.Errorf("measure %s: %w", wish.Track.Place, err)))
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

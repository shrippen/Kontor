package inbox

import (
	"context"
	"log/slog"
	"maps"

	"kontor/internal/model"
	"kontor/internal/plan"
)

// Meter decodes an audio file once and tells its loudness.
type Meter interface {
	Measure(ctx context.Context, file string) (model.Loudness, error)
}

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

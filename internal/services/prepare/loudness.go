package prepare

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

// louden adds the loudness tags to the wishes, as the owner's rules allow.
func (p *Planner) louden(ctx context.Context, wishes []plan.Wish, gains plan.Gains) error {
	if p.meter == nil {
		return nil
	}
	measured, err := p.measure(ctx, wishes)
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
	for i, tags := range plan.Loudness(tracks, measured, p.rules.Target, gains) {
		maps.Copy(wishes[i].Tags, p.rules.Tags.Only(tracks[i].Tags, tags))
	}
	return nil
}

// measure measures the files of the wishes.
func (p *Planner) measure(ctx context.Context, wishes []plan.Wish) ([]model.Loudness, error) {
	out := make([]model.Loudness, len(wishes))
	err := p.each(ctx, wishes, func(ctx context.Context, i int, file string) error {
		measured, err := p.meter.Measure(ctx, file)
		out[i] = measured
		return err
	})
	return out, err
}

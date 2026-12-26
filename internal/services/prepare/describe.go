package prepare

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/wrkit"
)

// Tempo tells the BPM of an audio file, 0 when it is not sure.
type Tempo interface {
	Tempo(ctx context.Context, file string, length time.Duration) (float64, error)
}

// Keys tells the musical key of an audio file, "" when it finds none.
type Keys interface {
	Key(ctx context.Context, file string) (string, error)
}

// describe adds tempo and key to the wishes where a track has none, as the
// owner's rules allow.
func (p *Planner) describe(ctx context.Context, wishes []plan.Wish) error {
	if p.tempo == nil && p.keys == nil {
		return nil
	}
	found := make([]model.Tags, len(wishes))
	err := p.each(ctx, wishes, func(ctx context.Context, i int, file string) error {
		var err error
		found[i], err = p.sound(ctx, wishes[i], file)
		return err
	})
	if err != nil {
		return err
	}
	for i, tags := range found {
		maps.Copy(wishes[i].Tags, p.rules.Tags.Only(wishes[i].Track.Tags, tags))
	}
	return nil
}

// sound is the tags a track lacks that its sound tells.
func (p *Planner) sound(ctx context.Context, wish plan.Wish, file string) (model.Tags, error) {
	out, after := model.Tags{}, plan.Merge(wish.Track.Tags, wish.Tags)
	if p.tempo != nil && noTempo(wrkit.Get(after, model.TagTempo)) {
		bpm, err := p.tempo.Tempo(ctx, file, wish.Track.Length)
		if err != nil {
			return nil, err
		}
		if bpm > 0 {
			out[model.TagTempo] = []string{fmt.Sprint(int(math.Round(bpm)))}
		}
	}
	if p.keys != nil && wrkit.Get(after, model.TagKey) == "" {
		key, err := p.keys.Key(ctx, file)
		if err != nil {
			return nil, err
		}
		if key != "" {
			out[model.TagKey] = []string{key}
		}
	}
	return out, nil
}

// noTempo says whether a BPM tag tells nothing: some programs write 0.
func noTempo(value string) bool { return strings.Trim(value, "0.") == "" }

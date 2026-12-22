package inbox

import (
	"context"
	"fmt"
	"maps"
	"math"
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

// UseTempo has every import find the tempo of tracks without one (E-17).
// Call it before the first preview, as UseKeys.
func (s *Service) UseTempo(tempo Tempo) { s.tempo = tempo }

// UseKeys has every import find the key of tracks without one (E-17).
func (s *Service) UseKeys(keys Keys) { s.keys = keys }

// listen adds to the wishes all that the sound of the files tells.
func (s *Service) listen(ctx context.Context, wishes []plan.Wish, gains plan.Gains) error {
	if err := s.louden(ctx, wishes, gains); err != nil {
		return err
	}
	return s.describe(ctx, wishes)
}

// describe adds tempo and key to the wishes where a track has none, as the
// owner's rules allow.
func (s *Service) describe(ctx context.Context, wishes []plan.Wish) error {
	if s.tempo == nil && s.keys == nil {
		return nil
	}
	found := make([]model.Tags, len(wishes))
	err := s.each(ctx, wishes, func(ctx context.Context, i int, file string) error {
		var err error
		found[i], err = s.sound(ctx, wishes[i], file)
		return err
	})
	if err != nil {
		return err
	}
	for i, tags := range found {
		maps.Copy(wishes[i].Tags, s.rules.Tags.Only(wishes[i].Track.Tags, tags))
	}
	return nil
}

// sound is the tags a track lacks that its sound tells.
func (s *Service) sound(ctx context.Context, wish plan.Wish, file string) (model.Tags, error) {
	out, after := model.Tags{}, plan.Merge(wish.Track.Tags, wish.Tags)
	if s.tempo != nil && wrkit.Get(after, model.TagTempo) == "" {
		bpm, err := s.tempo.Tempo(ctx, file, wish.Track.Length)
		if err != nil {
			return nil, err
		}
		if bpm > 0 {
			out[model.TagTempo] = []string{fmt.Sprint(int(math.Round(bpm)))}
		}
	}
	if s.keys != nil && wrkit.Get(after, model.TagKey) == "" {
		key, err := s.keys.Key(ctx, file)
		if err != nil {
			return nil, err
		}
		if key != "" {
			out[model.TagKey] = []string{key}
		}
	}
	return out, nil
}

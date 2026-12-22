package inbox

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"sync"

	"kontor/internal/drivers/ffmpeg"
	"kontor/internal/model"
	"kontor/internal/plan"
)

// Meter decodes an audio file once and tells its loudness and damage.
type Meter interface {
	Measure(ctx context.Context, file string) (model.Loudness, error)
}

// measuredAtOnce is how many files are decoded at the same time.
const measuredAtOnce = 4

// errDamaged means a file of the folder does not decode (E-13).
var errDamaged = errors.New("damaged")

// UseMeter has every import measure its tracks (E-13, E-17). Call it before
// the first preview.
func (s *Service) UseMeter(meter Meter) { s.meter = meter }

// measuredWishes is wishesOf with what measuring the files adds, see louden.
func (s *Service) measuredWishes(ctx context.Context, tracks []model.Track, release []model.ReleaseTrack, folder, releaseID string, tidy bool, origin model.ChangeOrigin) ([]plan.Wish, string, error) {
	wishes, err := s.wishesOf(tracks, release, folder, releaseID, tidy)
	if err != nil {
		return nil, "", err
	}
	damage, err := s.louden(ctx, wishes, origin)
	return wishes, damage, err
}

// louden adds the loudness tags to the wishes, as the owner's rules allow,
// and returns a warning that names the damaged files, or "". The automatic
// import takes no damaged folder: the warning is its error.
func (s *Service) louden(ctx context.Context, wishes []plan.Wish, origin model.ChangeOrigin) (string, error) {
	if s.meter == nil {
		return "", nil
	}
	measured, err := s.measure(ctx, wishes)
	if err != nil {
		return "", err
	}

	tracks := make([]model.Track, len(wishes))
	var damaged []string
	for i, wish := range wishes {
		tracks[i] = wish.Track
		if measured[i].Damage != "" {
			damaged = append(damaged, filepath.Base(wish.Track.Place.Rel)+": "+measured[i].Damage)
		}
	}
	if len(damaged) > 0 && origin == model.OriginAuto {
		return "", fmt.Errorf("%w: %s", errDamaged, strings.Join(damaged, "; "))
	}

	for i, tags := range plan.Loudness(tracks, measured, s.rules.Target) {
		maps.Copy(wishes[i].Tags, s.rules.Tags.Only(tracks[i].Tags, tags))
	}
	if len(damaged) == 0 {
		return "", nil
	}
	return errDamaged.Error() + ": " + strings.Join(damaged, "; "), nil
}

// measure measures the files of the wishes, a few at once. The first
// failure stops the others.
func (s *Service) measure(ctx context.Context, wishes []plan.Wish) ([]model.Loudness, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	out := make([]model.Loudness, len(wishes))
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
			measured, err := s.meter.Measure(ctx, file)
			if err != nil {
				err = fmt.Errorf("measure %s: %w", wish.Track.Place, err)
				if errors.Is(err, ffmpeg.ErrStopped) || errors.Is(err, ffmpeg.ErrMissing) {
					err = &outsideError{err}
				}
				cancel(err)
				return
			}
			out[i] = measured
		})
	}
	running.Wait()
	return out, context.Cause(ctx)
}

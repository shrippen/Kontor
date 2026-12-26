package lyrics

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// The search for many albums picked in the library (L-07). It is one job, so
// that it can be stopped; what it finds waits for the yes on each album's page.
const runSearchMany jobs.Kind = "lyrics.search.many"

// Many is what the page of the search for many albums shows.
type Many struct {
	Found   []model.FoundAlbum // picked albums with a text that was found
	Waiting bool
	Failed  error // of the last search
}

// Many returns what was found for the picked albums, from the database alone.
func (s *Service) Many() (Many, error) {
	found, err := s.parts.Store.FoundPicked()
	queue := s.parts.Sweeps
	return Many{Found: found, Waiting: queue.Busy(runSearchMany, ""), Failed: queue.Err(runSearchMany, "")}, err
}

// AskSearchMany queues the search for every track without lyrics of these
// albums. A second press while it goes on changes nothing.
func (s *Service) AskSearchMany(folders []string) error {
	if len(folders) == 0 || s.parts.Sweeps.Busy(runSearchMany, "") {
		return nil
	}
	folders = slices.Clone(folders)
	return s.parts.Sweeps.Add(jobs.Job{Kind: runSearchMany, Run: func(ctx context.Context) error {
		return s.searchMany(ctx, folders)
	}})
}

// StopSearchMany ends the search for many albums; what it found stays.
func (s *Service) StopSearchMany() { s.parts.Sweeps.Stop(runSearchMany, "") }

// searchMany searches one album after the other; one that fails does not hold
// up the others.
func (s *Service) searchMany(ctx context.Context, folders []string) error {
	var errs []error
	for _, folder := range folders {
		if ctx.Err() != nil {
			return nil
		}
		err := s.search(ctx, folder, "")
		if err != nil && ctx.Err() == nil && model.KindOf(err) != model.KindNotFound {
			errs = append(errs, fmt.Errorf("%s: %w", folder, err))
		}
	}
	return errors.Join(errs...)
}

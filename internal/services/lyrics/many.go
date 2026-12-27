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
	// Ran says that there was a search since the start. Of it: the albums it
	// asked about, the texts it found and the sources that did not answer,
	// e.g. "lrclib, genius".
	Ran      bool
	Searched int
	Texts    int
	Missed   string
}

// sums is what a search of many came to.
type sums struct {
	albums, texts int
	missed        string
}

// Many returns what was found for the picked albums, from the database alone.
func (s *Service) Many() (Many, error) {
	queue := s.parts.Sweeps
	out := Many{Waiting: queue.Busy(runSearchMany, ""), Failed: queue.Err(runSearchMany, "")}
	if last := s.swept.Load(); last != nil {
		out.Ran, out.Searched, out.Texts, out.Missed = true, last.albums, last.texts, last.missed
	}
	var err error
	out.Found, err = s.foundPicked()
	return out, err
}

// foundPicked counts by album the texts the pages of the albums offer.
func (s *Service) foundPicked() ([]model.FoundAlbum, error) {
	finds, err := s.parts.Store.FoundPicked()
	if err != nil {
		return nil, err
	}
	sides, err := s.parts.Store.PickedSides()
	if err != nil {
		return nil, err
	}

	var out []model.FoundAlbum
	sure := map[string]map[string]string{} // folder → track → stamp
	for _, one := range finds {
		folder := one.Album.Folder
		if !offered(queryOf(one.Album, one.Track), one.Track, one.Find, one.Marked, sides[folder]) {
			continue
		}
		// The finds come sorted by album.
		if len(out) == 0 || out[len(out)-1].Folder != folder {
			out = append(out, model.FoundAlbum{Folder: folder, Artist: one.Album.Artist, Title: one.Album.Title})
			sure[folder] = map[string]string{}
		}
		album := &out[len(out)-1]
		if !one.Find.Sure {
			album.Unsure++
			continue
		}
		album.Sure++
		sure[folder][one.Track.Name] = shownFind(one.Find).Stamp
	}
	for i := range out {
		out[i].Stamp = stampOf(sure[out[i].Folder])
	}
	return out, nil
}

// AskSearchMany queues the search for every track without lyrics of these
// albums. A second press while it goes on changes nothing.
func (s *Service) AskSearchMany(folders []string) error {
	if len(folders) == 0 || s.parts.Sweeps.Busy(runSearchMany, "") {
		return nil
	}
	kept := make([][]byte, len(folders))
	for i, folder := range folders {
		kept[i] = []byte(folder)
	}
	return jobs.AddData(s.parts.Sweeps, runSearchMany, "", kept, s.manyWork)
}

// StopSearchMany ends the search for many albums; what it found stays.
func (s *Service) StopSearchMany() { s.parts.Sweeps.Stop(runSearchMany, "") }

// searchMany searches one album after the other; one that fails does not hold
// up the others.
func (s *Service) searchMany(ctx context.Context, folders []string) error {
	s.swept.Store(nil)
	var errs []error
	var missed []model.LyricSource
	searched, texts := 0, 0
	for _, folder := range folders {
		if ctx.Err() != nil {
			break
		}
		found, down, err := s.search(ctx, folder, "")
		texts += found
		missed = append(missed, down...)
		if ctx.Err() != nil {
			break
		}
		searched++
		if err != nil && model.KindOf(err) != model.KindNotFound {
			errs = append(errs, fmt.Errorf("%s: %w", folder, err))
		}
	}

	slices.Sort(missed)
	s.swept.Store(&sums{albums: searched, texts: texts, missed: sources(slices.Compact(missed))})
	// Cut short, it says so: else the job counts as done and is not kept.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(errs...)
}

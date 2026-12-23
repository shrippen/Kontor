package inbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// mostPrinted is the most audio files a folder may hold to be asked
	// about by its sound: each file costs a request.
	mostPrinted = 40
	// printedAtOnce is how many files are decoded at a time, over all
	// searches.
	printedAtOnce = 2
	// unheardAgain is when a folder is asked about again whose sound got no
	// answer.
	unheardAgain = time.Hour
)

// Tags of a release that tell it apart and model names no constant for.
const (
	tagCatalogNumber = "CATALOGNUMBER"
	tagMedia         = "MEDIA"
)

// Printer takes the fingerprint of an audio file and tells how long it
// plays; "" for a file it cannot decode.
type Printer interface {
	Print(ctx context.Context, file string) (string, time.Duration, error)
}

// Finder tells what is known of a fingerprint.
type Finder interface {
	Lookup(ctx context.Context, fingerprint string, length time.Duration) (model.Heard, error)
}

// prints is how the sound of files is asked about.
type prints struct {
	printer Printer
	finder  Finder
	slots   chan struct{} // one per file being worked on
	refused atomic.Bool   // the keys are: nothing more is asked until Kontor restarts
}

// UseFingerprint has a search ask by the sound of the files when their tags
// lead to no sure release (E-16). Call it before the first search.
func (s *Service) UseFingerprint(printer Printer, finder Finder) {
	s.prints = &prints{printer: printer, finder: finder, slots: make(chan struct{}, printedAtOnce)}
}

// heardCandidates returns the releases the sound of a folder points to and
// the scored candidates lack, scored like those. None when one of them is
// sure already or the folder is a bootleg or too large. unheard says the sound
// could not be asked about: the search goes on without, and comes again.
func (s *Service) heardCandidates(ctx context.Context, folder string, tracks []model.Track, query model.Query, scored []model.Candidate, fresh freshness) (found []model.Candidate, unheard bool, err error) {
	sure := func(c model.Candidate) bool { return sureOne(c, s.rules.Sure) }
	if isBootleg(folder) || len(tracks) > mostPrinted || slices.ContainsFunc(scored, sure) {
		return nil, false, nil
	}
	if !s.hears() {
		return nil, true, nil
	}
	heard, err := s.heardOf(ctx, tracks)
	if ctx.Err() != nil {
		return nil, true, ctx.Err()
	}
	if errors.Is(err, model.ErrKeyRefused) {
		s.prints.refused.Store(true)
	}
	if err != nil {
		slog.Warn("searching without the fingerprint", "folder", folder, "err", err)
		return nil, true, nil
	}

	untold := strings.TrimSpace(query.Artist) == "" || strings.TrimSpace(query.Album) == ""
	var out []model.Candidate
	for _, id := range match.Explaining(heard) {
		if slices.ContainsFunc(scored, func(c model.Candidate) bool { return c.ReleaseID == id }) {
			continue
		}
		out = append(out, model.Candidate{ReleaseID: id, ByFingerprint: true, Untold: untold})
	}
	if err := s.score(ctx, tracks, out, fresh); err != nil {
		return nil, false, err
	}
	// One that does not load has no name to show.
	return slices.DeleteFunc(out, func(c model.Candidate) bool { return c.Unscored != "" }), false, nil
}

// hears says whether the sound of files can be asked about.
func (s *Service) hears() bool { return s.prints != nil && !s.prints.refused.Load() }

// heardOf asks about each file. The first failure stops the rest.
func (s *Service) heardOf(ctx context.Context, tracks []model.Track) ([]model.Heard, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	out := make([]model.Heard, len(tracks))
	var running sync.WaitGroup
	for i, track := range tracks {
		s.prints.slots <- struct{}{}
		if ctx.Err() != nil {
			<-s.prints.slots
			break
		}
		running.Go(func() {
			defer func() { <-s.prints.slots }()
			heard, err := s.heardAt(ctx, track.Place)
			if err != nil {
				stop(err)
				return
			}
			out[i] = heard
		})
	}
	running.Wait()
	return out, context.Cause(ctx)
}

// heardAt is what is known of the sound of one file. The answer is kept by
// the file's hash, so a file is decoded and asked about once, also when the
// search itself is asked anew; releases AcoustID learns later come once the
// answer expired.
func (s *Service) heardAt(ctx context.Context, place model.Place) (model.Heard, error) {
	sum, err := scan.SumAt(s.folders, place)
	if err != nil {
		return model.Heard{}, err
	}
	q := question{service: serviceHeard, request: sum, fresh: askKept}
	heard, _, err := recall(ctx, s.memory, q, func() (model.Heard, bool, error) {
		file, err := s.folders.Abs(place)
		if err != nil {
			return model.Heard{}, false, err
		}
		fingerprint, length, err := s.prints.printer.Print(ctx, file)
		if err != nil || fingerprint == "" {
			return model.Heard{}, false, err
		}
		heard, err := s.prints.finder.Lookup(ctx, fingerprint, length)
		return heard, len(heard.Releases) > 0, err
	})
	return heard, err
}

// described fills in what tells a release apart from the tags it proposes: a
// release found by its sound comes with its ID only.
func described(c model.Candidate, tags model.Tags) model.Candidate {
	c.Title = wrkit.Get(tags, model.TagAlbum)
	c.Year = wrkit.Year(tags, model.TagDate)
	c.Country = wrkit.Get(tags, model.TagReleaseCountry)
	c.Label = wrkit.Get(tags, model.TagLabel)
	c.CatalogNumber = wrkit.Get(tags, tagCatalogNumber)
	c.Format = wrkit.Get(tags, tagMedia)
	return c
}

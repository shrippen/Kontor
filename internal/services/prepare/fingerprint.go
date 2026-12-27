package prepare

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
	// UnheardAgain is when a folder is asked about again whose sound got no
	// answer.
	UnheardAgain = time.Hour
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

// heardCandidates returns the releases the sound of a folder points to and
// the scored candidates lack, scored like those. None when one of them is
// sure already or the folder is a bootleg or too large. unheard says the sound
// could not be asked about: the search goes on without, and comes again.
func (p *Planner) heardCandidates(ctx context.Context, folder string, tracks []model.Track, query model.Query, scored []model.Candidate, fresh Freshness, loaded map[string]model.Release) (found []model.Candidate, unheard bool, err error) {
	sure := func(c model.Candidate) bool { return SureOne(c, p.rules.Sure) }
	if IsBootleg(folder) || len(tracks) > mostPrinted || slices.ContainsFunc(scored, sure) {
		return nil, false, nil
	}
	if !p.Hears() {
		return nil, true, nil
	}
	heard, err := p.hear(ctx, folder, tracks)
	if ctx.Err() != nil {
		return nil, true, ctx.Err()
	}
	if err != nil {
		return nil, true, nil
	}

	untold := strings.TrimSpace(query.Artist) == "" || strings.TrimSpace(query.Album) == ""
	var out []model.Candidate
	for _, id := range match.Explaining(heard) {
		if at := slices.IndexFunc(scored, func(c model.Candidate) bool { return c.ReleaseID == id }); at >= 0 {
			// The sound tells what the wider search only guessed.
			scored[at].ByFingerprint = scored[at].ByFingerprint || scored[at].Wide
			scored[at].Wide = false
			continue
		}
		out = append(out, model.Candidate{ReleaseID: id, ByFingerprint: true, Untold: untold})
	}
	if err := p.score(ctx, tracks, out, fresh, loaded); err != nil {
		return nil, false, err
	}
	// One that does not load has no name to show.
	return slices.DeleteFunc(out, func(c model.Candidate) bool { return c.Unscored != "" }), false, nil
}

// hear asks about the sound of the tracks of a folder and notes on each the
// recordings it is. A failure is logged here; a refused key ends the asking.
func (p *Planner) hear(ctx context.Context, folder string, tracks []model.Track) ([]model.Heard, error) {
	heard, err := p.heardOf(ctx, tracks)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, model.ErrKeyRefused) {
		p.prints.refused.Store(true)
	}
	if err != nil {
		slog.Warn("going on without the fingerprint", "folder", folder, "err", err)
		return nil, err
	}

	for i := range tracks {
		tracks[i].Recordings = heard[i].Recordings
	}
	return heard, nil
}

// assign is match.Assign. Where that cannot tell, the sound of the files is
// asked about, a hint for a second try (E-16). Without keys or fpcalc, for a
// bootleg or a large folder it stays as match says.
func (p *Planner) assign(ctx context.Context, folder string, tracks []model.Track, release []model.ReleaseTrack) ([]int, error) {
	order, err := match.Assign(tracks, release)
	open := err != nil && len(tracks) <= min(len(release), mostPrinted)
	if !open || !p.Hears() || IsBootleg(folder) {
		return order, err
	}
	if _, failed := p.hear(ctx, folder, tracks); failed != nil {
		return order, err
	}
	return match.Assign(tracks, release)
}

// Hears says whether the sound of files can be asked about.
func (p *Planner) Hears() bool { return p.prints != nil && !p.prints.refused.Load() }

// heardOf asks about each file. The first failure stops the rest.
func (p *Planner) heardOf(ctx context.Context, tracks []model.Track) ([]model.Heard, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	out := make([]model.Heard, len(tracks))
	var running sync.WaitGroup
	for i, track := range tracks {
		p.prints.slots <- struct{}{}
		if ctx.Err() != nil {
			<-p.prints.slots
			break
		}
		running.Go(func() {
			defer func() { <-p.prints.slots }()
			heard, err := p.heardAt(ctx, track.Place)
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
func (p *Planner) heardAt(ctx context.Context, place model.Place) (model.Heard, error) {
	sum, err := scan.SumAt(p.folders, place)
	if err != nil {
		return model.Heard{}, err
	}
	q := question{service: serviceHeard, request: sum, fresh: AskKept}
	heard, _, err := recall(ctx, p.memory, q, func() (model.Heard, bool, error) {
		file, err := p.folders.Abs(place)
		if err != nil {
			return model.Heard{}, false, err
		}
		fingerprint, length, err := p.prints.printer.Print(ctx, file)
		if err != nil || fingerprint == "" {
			return model.Heard{}, false, err
		}
		heard, err := p.prints.finder.Lookup(ctx, fingerprint, length)
		return heard, len(heard.Releases)+len(heard.Recordings) > 0, err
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
	c.CatalogNumber = wrkit.Get(tags, model.TagCatalogNumber)
	c.Format = wrkit.Get(tags, model.TagMedia)
	return c
}

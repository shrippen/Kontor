package concerts

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/drivers/ticketmaster"
	"kontor/internal/model"
	"kontor/internal/repos"
)

const (
	// giveUp failures in a row take a source for gone until the next run.
	giveUp = 3
	// bundled is how many artists one search of MusicBrainz names.
	bundled = 20
)

// due are the artists a source is to be asked about now: those never asked
// first, then those asked longest ago, so that some that always fail do not
// keep the others from their turn.
func (s *Service) due(source model.OutsideService, artists []artist, now time.Time) ([]artist, error) {
	asked, err := s.parts.Store.Asked(source)
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(slices.Clone(artists), func(a artist) bool {
		last, ever := asked[a.ID]
		wait := renewAfter
		if !last.OK {
			wait = retryAfter
		}
		return ever && now.Sub(last.At) < wait
	})
	slices.SortStableFunc(out, func(a, b artist) int { return asked[a.ID].At.Compare(asked[b.ID].At) })
	return out, nil
}

// outcome is what a run has heard of one source.
type outcome struct {
	source  model.OutsideService
	trouble model.SourceTrouble
	inRow   int
}

// failed notes a failed ask of these artists and says whether the source is to
// be left for this run.
func (s *Service) failed(o *outcome, artists []artist, err error, now time.Time) (stop bool, _ error) {
	slog.Warn("ask for concerts", "source", o.source, "err", err)
	switch {
	case errors.Is(err, model.ErrKeyRefused):
		o.trouble = model.TroubleKey
		return true, nil
	case errors.Is(err, ticketmaster.ErrBusy):
		o.trouble = model.TroubleBusy
		return true, nil
	}
	o.trouble = model.TroubleAnswer
	o.inRow++
	for _, a := range artists {
		if err := s.parts.Store.SetAsked(o.source, a.ID, repos.Tried{At: now}); err != nil {
			return true, err
		}
	}
	return o.inRow == giveUp, nil
}

// note keeps the outcome. A run with nothing to ask leaves what was last heard.
func (s *Service) note(o outcome, asked int, now time.Time) error {
	if asked == 0 {
		sources, err := s.parts.Store.Sources()
		if err != nil {
			return err
		}
		o.trouble = sources[o.source].Trouble
	}
	return s.parts.Store.SetSource(o.source, o.trouble, now)
}

func (s *Service) askTickets(ctx context.Context, artists []artist, now time.Time) error {
	pending, err := s.due(model.ServiceTicketmaster, artists, now)
	if err != nil {
		return err
	}
	// Watched by ID alone there is no name to search for yet: not asked.
	pending = slices.DeleteFunc(pending, func(a artist) bool { return a.Name == "" || a.Name == a.ID })
	o := outcome{source: model.ServiceTicketmaster}
	for _, a := range pending {
		found, err := s.ticketsOf(ctx, a, now)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			stop, err := s.failed(&o, []artist{a}, err, now)
			if err != nil {
				return err
			}
			if stop {
				break
			}
			continue
		}
		if err := s.parts.Store.Replace(o.source, a.ID, found, now); err != nil {
			return err
		}
		o.inRow, o.trouble = 0, model.TroubleNone
	}
	return s.note(o, len(pending), now)
}

// ticketsOf are the coming concerts Ticketmaster has of an artist. Whom it
// knows is kept as long as an answer.
func (s *Service) ticketsOf(ctx context.Context, a artist, now time.Time) ([]model.Concert, error) {
	id, asked, err := s.parts.Store.Attraction(a.ID)
	if err != nil {
		return nil, err
	}
	if now.Sub(asked) >= renewAfter {
		if id, err = s.parts.Tickets.Attraction(ctx, model.Artist{ID: a.ID, Name: a.Name}); err != nil {
			return nil, err
		}
		if err := s.parts.Store.SetAttraction(a.ID, id, now); err != nil {
			return nil, err
		}
	}
	if id == "" {
		return nil, nil
	}

	found, err := s.parts.Tickets.Events(ctx, id)
	if err != nil {
		return nil, err
	}
	today := now.Format(model.DateFormat)
	found = slices.DeleteFunc(found, func(c model.Concert) bool { return c.Date < today })
	for i := range found {
		found[i].Artist = a.ID
	}
	return found, nil
}

// askEvents asks MusicBrainz, many artists at once.
func (s *Service) askEvents(ctx context.Context, artists []artist, now time.Time) error {
	pending, err := s.due(model.ServiceMusicBrainz, artists, now)
	if err != nil {
		return err
	}
	o := outcome{source: model.ServiceMusicBrainz}
	for bundle := range slices.Chunk(pending, bundled) {
		found, err := s.eventsOf(ctx, bundle, now)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var unplaced *placesError
		if err == nil || errors.As(err, &unplaced) {
			if err := s.keepEvents(bundle, found, now); err != nil {
				return err
			}
		}
		if err != nil {
			// Noted as failed after keeping, so the places are asked for soon.
			stop, err := s.failed(&o, bundle, err, now)
			if err != nil {
				return err
			}
			if stop {
				break
			}
			continue
		}
		o.inRow, o.trouble = 0, model.TroubleNone
	}
	return s.note(o, len(pending), now)
}

// keepEvents replaces what is kept of each artist of the bundle.
func (s *Service) keepEvents(bundle []artist, found []model.Concert, now time.Time) error {
	for _, a := range bundle {
		of := slices.DeleteFunc(slices.Clone(found), func(c model.Concert) bool { return c.Artist != a.ID })
		if err := s.parts.Store.Replace(model.ServiceMusicBrainz, a.ID, of, now); err != nil {
			return err
		}
	}
	return nil
}

// placesError is a failed search for places: the events are there all the same.
type placesError struct{ error }

func (e *placesError) Unwrap() error { return e.error }

// eventsOf are the coming events of the artists, placed. With a placesError
// those of places not known before have none.
func (s *Service) eventsOf(ctx context.Context, artists []artist, now time.Time) ([]model.Concert, error) {
	ids := make([]string, len(artists))
	for i, a := range artists {
		ids[i] = a.ID
	}
	found, err := s.parts.MusicBrainz.Events(ctx, ids, now)
	if err != nil {
		return nil, err
	}
	places, err := s.places(ctx, found, now)
	for i := range found {
		p := places[found[i].Venue.ID]
		found[i].Venue.City, found[i].Venue.At = p.City, p.At
	}
	return found, err
}

// places returns where the venues of the events are, asking for those not
// known. One MusicBrainz does not answer for is kept without coordinates, so it
// is not asked again and again.
func (s *Service) places(ctx context.Context, found []model.Concert, now time.Time) (map[string]model.Venue, error) {
	known, err := s.parts.Store.Places(now.Add(-placesFor))
	if err != nil {
		return nil, err
	}
	unknown := map[string]model.Venue{}
	for _, c := range found {
		if _, ok := known[c.Venue.ID]; !ok && c.Venue.ID != "" {
			unknown[c.Venue.ID] = c.Venue
		}
	}
	if len(unknown) == 0 {
		return known, nil
	}

	ids := make([]string, 0, len(unknown))
	for id := range unknown {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	answered, err := s.parts.MusicBrainz.Places(ctx, ids)
	if err != nil {
		return known, &placesError{err}
	}
	for _, p := range answered {
		unknown[p.ID] = p
	}

	keep := make([]model.Venue, 0, len(ids))
	for _, id := range ids {
		keep = append(keep, unknown[id])
		known[id] = unknown[id]
	}
	return known, s.parts.Store.SetPlaces(keep, now)
}

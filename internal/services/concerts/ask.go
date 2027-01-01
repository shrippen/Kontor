package concerts

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/rounds"
)

// bundled is how many artists one search of MusicBrainz names.
const bundled = 20

// due are the artists a source is to be asked about now.
func (s *Service) due(source model.OutsideService, artists []artist, now time.Time) ([]artist, error) {
	asked, err := s.parts.Store.Asked(source)
	if err != nil {
		return nil, err
	}
	waits := rounds.Waits{Answered: renewAfter, Failed: retryAfter}
	return rounds.Due(artists, func(a artist) string { return a.ID }, asked, waits, now), nil
}

// failed notes a failed ask of these artists. A spent day or a refused key
// halts the round; why then says which.
func (s *Service) failed(source model.OutsideService, artists []artist, err error, now time.Time, why *model.SourceTrouble) (rounds.Reply, error) {
	slog.Warn("ask for concerts", "source", source, "err", err)
	switch {
	case errors.Is(err, model.ErrKeyRefused):
		*why = model.TroubleKey
		return rounds.Halt, nil
	case errors.Is(err, model.ErrTooMany):
		*why = model.TroubleBusy
		return rounds.Halt, nil
	}
	for _, a := range artists {
		if err := s.parts.Store.SetAsked(source, a.ID, repos.Tried{At: now}); err != nil {
			return rounds.Failed, err
		}
	}
	return rounds.Failed, nil
}

// note keeps the trouble of a run: why it was halted, else whether the source
// is disturbed. A run with nothing to ask leaves what was last heard.
func (s *Service) note(source model.OutsideService, halted model.SourceTrouble, disturbed bool, asked int, now time.Time) error {
	trouble := halted
	if trouble == model.TroubleNone && disturbed {
		trouble = model.TroubleAnswer
	}
	if asked == 0 {
		sources, err := s.parts.Store.Sources()
		if err != nil {
			return err
		}
		trouble = sources[source].Trouble
	}
	return s.parts.Store.SetSource(source, trouble, now)
}

func (s *Service) askTickets(ctx context.Context, artists []artist, now time.Time) error {
	pending, err := s.due(model.ServiceTicketmaster, artists, now)
	if err != nil {
		return err
	}
	// Watched by ID alone there is no name to search for yet: not asked.
	pending = slices.DeleteFunc(pending, func(a artist) bool { return a.Name == "" || a.Name == a.ID })
	source, halted := model.ServiceTicketmaster, model.TroubleNone
	disturbed, err := rounds.Each(pending, func(a artist) (rounds.Reply, error) {
		found, err := s.ticketsOf(ctx, a, now)
		if ctx.Err() != nil {
			return rounds.Failed, ctx.Err()
		}
		if err != nil {
			return s.failed(source, []artist{a}, err, now, &halted)
		}
		return rounds.Answered, s.parts.Store.Replace(source, a.ID, found, now)
	})
	if err != nil {
		return err
	}
	return s.note(source, halted, disturbed, len(pending), now)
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
	source, halted := model.ServiceMusicBrainz, model.TroubleNone
	bundles := slices.Collect(slices.Chunk(pending, bundled))
	disturbed, err := rounds.Each(bundles, func(bundle []artist) (rounds.Reply, error) {
		found, err := s.eventsOf(ctx, bundle, now)
		if ctx.Err() != nil {
			return rounds.Failed, ctx.Err()
		}
		var unplaced *placesError
		if err == nil || errors.As(err, &unplaced) {
			if err := s.keepEvents(bundle, found, now); err != nil {
				return rounds.Failed, err
			}
		}
		if err != nil {
			// Noted as failed after keeping, so the places are asked for soon.
			return s.failed(source, bundle, err, now, &halted)
		}
		return rounds.Answered, nil
	})
	if err != nil {
		return err
	}
	return s.note(source, halted, disturbed, len(pending), now)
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
// those of places never known have none.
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
		// What was known before its time was up is better than nothing.
		old, readErr := s.parts.Store.Places(time.Time{})
		if readErr != nil {
			return nil, readErr
		}
		return old, &placesError{err}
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

package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/wrkit"
)

// The services whose answers are kept (A-14). An answer is kept as Kontor
// read it: raise the number when Kontor asks for more or reads it
// differently, so older answers do not count.
const (
	serviceRelease = "musicbrainz release 2"
	serviceSearch  = "musicbrainz search 1"
	serviceAddress = "musicbrainz address 1"
	serviceLyrics  = "lrclib"
	serviceGenres  = "lastfm genres 1"
	serviceHeard   = "acoustid 1"
)

// freshness says whether a kept answer will do.
type freshness int

const (
	askKept freshness = iota // a kept answer will do
	askAnew                  // the owner asked: the service is asked, the answer kept
)

// freshFor is the freshness of a preview: the owner who names a release
// wants what the services say now.
func freshFor(origin model.ChangeOrigin, releaseID string) freshness {
	if origin == model.OriginOwner && releaseID != "" {
		return askAnew
	}
	return askKept
}

// memory is where answers are kept and for how long; without a store
// nothing is kept, a duration of 0 keeps nothing of its kind.
type memory struct {
	store         *repos.Answers
	found, missed time.Duration
}

// since is the oldest an answer may be at now.
func (m memory) since(now time.Time) repos.Since {
	return repos.Since{Found: now.Add(-m.found), Missed: now.Add(-m.missed)}
}

// Remember keeps what MusicBrainz, LRCLIB, Last.fm and AcoustID answer in store
// (A-14): an answer for found, "nothing there" for missed. Call it before use.
func (s *Service) Remember(store *repos.Answers, found, missed time.Duration) {
	s.memory = memory{store: store, found: found, missed: missed}
}

// Forget deletes the answers that expired.
func (s *Service) Forget() error {
	if s.memory.store == nil {
		return nil
	}
	return s.memory.store.Expire(s.memory.since(time.Now()))
}

// question is one request to a service.
type question struct {
	service, request string
	fresh            freshness
}

// recall answers a question from memory, else with ask, and keeps what ask
// says. ask returns false for "nothing there", a real answer too; an error
// or a cancel is never kept. A memory that fails only costs a request.
func recall[T any](ctx context.Context, m memory, q question, ask func() (T, bool, error)) (T, bool, error) {
	var answer T
	if m.store == nil {
		return ask()
	}

	if q.fresh == askKept {
		text, ok, err := m.store.Get(q.service, q.request, m.since(time.Now()))
		if ok && text == "" {
			return answer, false, nil
		}
		if ok {
			err = json.Unmarshal([]byte(text), &answer)
		}
		if ok && err == nil {
			return answer, true, nil
		}
		if err != nil {
			slog.Warn("read a kept answer", "service", q.service, "err", err)
		}
	}

	answer, found, err := ask()
	if err != nil || ctx.Err() != nil {
		return answer, found, err
	}
	if err := keep(m, q, answer, found); err != nil {
		slog.Warn("keep an answer", "service", q.service, "err", err)
	}
	return answer, found, nil
}

// keep stores an answer. One not to be kept takes the older one with it,
// which would else come back.
func keep(m memory, q question, answer any, found bool) error {
	lasts, text := m.missed, ""
	if found {
		data, err := json.Marshal(answer)
		if err != nil {
			return err
		}
		lasts, text = m.found, string(data)
	}
	if lasts == 0 {
		return m.store.Delete(q.service, q.request)
	}
	return m.store.Set(q.service, q.request, text, time.Now())
}

// release is the client's Release, from memory if fresh allows.
func (s *Service) release(ctx context.Context, id string, fresh freshness) (model.Release, error) {
	id, ok := musicbrainz.ReleaseID(id)
	if !ok {
		return s.mb.Release(ctx, id) // the client says what is wrong
	}

	q := question{service: serviceRelease, request: id, fresh: fresh}
	release, found, err := recall(ctx, s.memory, q, func() (model.Release, bool, error) {
		release, err := s.mb.Release(ctx, id)
		if errors.Is(err, musicbrainz.ErrNotFound) {
			return model.Release{}, false, nil
		}
		return release, err == nil, err
	})
	if err == nil && !found {
		return release, fmt.Errorf("release %s: %w", id, musicbrainz.ErrNotFound)
	}
	if err == nil && s.rules.Names == model.NamesEnglish { // after the memory: the setting may change
		release = wrkit.EnglishArtists(release)
	}
	return release, err
}

// releases is the client's Search, from memory if fresh allows.
func (s *Service) releases(ctx context.Context, query model.Query, fresh freshness) ([]model.Candidate, error) {
	q := question{service: serviceSearch, request: fmt.Sprintf("%q %q %d", query.Artist, query.Album, query.Tracks), fresh: fresh}
	out, _, err := recall(ctx, s.memory, q, func() ([]model.Candidate, bool, error) {
		out, err := s.mb.Search(ctx, query)
		return out, len(out) > 0, err
	})
	return out, err
}

// linked is the client's ByAddress, from memory if fresh allows.
func (s *Service) linked(ctx context.Context, address string, fresh freshness) ([]model.Candidate, error) {
	q := question{service: serviceAddress, request: address, fresh: fresh}
	out, _, err := recall(ctx, s.memory, q, func() ([]model.Candidate, bool, error) {
		out, err := s.mb.ByAddress(ctx, address)
		return out, len(out) > 0, err
	})
	return out, err
}

// words is Lyrics.Find, from memory if fresh allows. The request names
// whole seconds, as LRCLIB's does.
func (s *Service) words(ctx context.Context, artist, title string, length time.Duration, fresh freshness) (string, error) {
	q := question{service: serviceLyrics, request: fmt.Sprintf("%q %q %.0f", artist, title, length.Seconds()), fresh: fresh}
	text, _, err := recall(ctx, s.memory, q, func() (string, bool, error) {
		text, err := s.lyrics.Find(ctx, artist, title, length)
		return text, text != "", err
	})
	return text, err
}

// genresOf is askGenres, from memory if fresh allows.
func (s *Service) genresOf(ctx context.Context, ask genreQuestion, fresh freshness) ([]string, error) {
	q := question{service: serviceGenres, request: fmt.Sprintf("%q %q %q", ask.Artist, ask.Album, ask.Else), fresh: fresh}
	out, _, err := recall(ctx, s.memory, q, func() ([]string, bool, error) {
		out, err := s.askGenres(ctx, ask)
		return out, len(out) > 0, err
	})
	return out, err
}

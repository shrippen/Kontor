package prepare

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
	serviceRelease = model.AnswersRelease
	serviceSearch  = "musicbrainz search 1"
	serviceGroup   = "musicbrainz editions 1"
	serviceAddress = "musicbrainz address 1"
	serviceGenres  = "lastfm genres 1"
	serviceHeard   = "acoustid 2"
)

// Freshness says whether a kept answer will do.
type Freshness int

const (
	AskKept Freshness = iota // a kept answer will do
	AskAnew                  // the owner asked: the service is asked, the answer kept
)

// freshFor is the freshness of a preview: the owner who names a release
// wants what the services say now.
func freshFor(origin model.ChangeOrigin, releaseID string) Freshness {
	if origin == model.OriginOwner && releaseID != "" {
		return AskAnew
	}
	return AskKept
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

// Forget deletes the answers that expired.
func (p *Planner) Forget() error {
	if p.memory.store == nil {
		return nil
	}
	return p.memory.store.Expire(p.memory.since(time.Now()))
}

// question is one request to a service.
type question struct {
	service, request string
	fresh            Freshness
}

// recall answers a question from memory, else with ask, and keeps what ask
// says. ask returns false for "nothing there", a real answer too; an error
// or a cancel is never kept. A memory that fails only costs a request.
func recall[T any](ctx context.Context, m memory, q question, ask func() (T, bool, error)) (T, bool, error) {
	var answer T
	if m.store == nil {
		return ask()
	}

	if q.fresh == AskKept {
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
func (p *Planner) release(ctx context.Context, id string, fresh Freshness) (model.Release, error) {
	id, ok := musicbrainz.ReleaseID(id)
	if !ok {
		return p.mb.Release(ctx, id) // the client says what is wrong
	}

	q := question{service: serviceRelease, request: id, fresh: fresh}
	release, found, err := recall(ctx, p.memory, q, func() (model.Release, bool, error) {
		release, err := p.mb.Release(ctx, id)
		if errors.Is(err, musicbrainz.ErrNotFound) {
			return model.Release{}, false, nil
		}
		return release, err == nil, err
	})
	if err == nil && !found {
		return release, fmt.Errorf("release %s: %w", id, musicbrainz.ErrNotFound)
	}
	if err == nil { // after the memory: the setting may change
		release = wrkit.NamedArtists(release, p.rules.Names)
	}
	return release, err
}

// KeptNames are the names the artist of a release may have, from the answer
// kept for it, however old; none without one. Nothing is asked: pages use it.
func (p *Planner) KeptNames(id string) (model.Candidate, error) {
	named := model.Candidate{ReleaseID: id}
	if p.memory.store == nil {
		return named, nil
	}
	ever := time.Unix(0, 0)
	text, ok, err := p.memory.store.Get(serviceRelease, id, repos.Since{Found: ever, Missed: ever})
	if err != nil || !ok || text == "" {
		return named, err
	}
	var release model.Release
	if err := json.Unmarshal([]byte(text), &release); err != nil {
		slog.Warn("read a kept answer", "service", serviceRelease, "err", err)
		return named, nil
	}
	return completed(named, wrkit.NamedArtists(release, p.rules.Names)), nil
}

// releases is the client's Search, from memory if fresh allows.
func (p *Planner) releases(ctx context.Context, query model.Query, fresh Freshness) ([]model.Candidate, error) {
	q := question{service: serviceSearch, request: fmt.Sprintf("%q %q %d", query.Artist, query.Album, query.Tracks), fresh: fresh}
	out, _, err := recall(ctx, p.memory, q, func() ([]model.Candidate, bool, error) {
		out, err := p.mb.Search(ctx, query)
		return out, len(out) > 0, err
	})
	return out, err
}

// linked is the client's ByAddress, from memory if fresh allows.
func (p *Planner) linked(ctx context.Context, address string, fresh Freshness) ([]model.Candidate, error) {
	q := question{service: serviceAddress, request: address, fresh: fresh}
	out, _, err := recall(ctx, p.memory, q, func() ([]model.Candidate, bool, error) {
		out, err := p.mb.ByAddress(ctx, address)
		return out, len(out) > 0, err
	})
	return out, err
}

// editions is the client's Editions, from memory if fresh allows.
func (p *Planner) editions(ctx context.Context, group string, fresh Freshness) ([]model.Edition, error) {
	q := question{service: serviceGroup, request: group, fresh: fresh}
	out, _, err := recall(ctx, p.memory, q, func() ([]model.Edition, bool, error) {
		out, err := p.mb.Editions(ctx, group)
		return out, len(out) > 0, err
	})
	return out, err
}

// genresOf is askGenres, from memory if fresh allows.
func (p *Planner) genresOf(ctx context.Context, ask genreQuestion, fresh Freshness) ([]string, error) {
	q := question{service: serviceGenres, request: fmt.Sprintf("%q %q %q", ask.Artist, ask.Album, ask.Else), fresh: fresh}
	out, _, err := recall(ctx, p.memory, q, func() ([]string, bool, error) {
		out, err := p.askGenres(ctx, ask)
		return out, len(out) > 0, err
	})
	return out, err
}

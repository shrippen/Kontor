// Package discover finds music that fits the collection and is not in it
// (#285): similar artists it lacks, and studio albums it lacks of its own
// artists. It changes no music and fetches none.
//
//	Ask ─► queue ─► Run ─► ReadPlays ─► seeds by weight
//	                  ├──► sources: similar artists of a few seeds ─► kontor.db
//	                  ├──► MusicBrainz: discographies of a few seeds ─► kontor.db
//	                  └──► checks.Similar ─► discover_found
//	Overview ◄── kontor.db alone
//
// The sources learn the ID or name of the artists asked for, no plays.
// ReadPlays serves the concerts too.
package discover

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/wrkit"
)

const (
	runSearch jobs.Kind = "discover.search"

	// perRun is how many artists a run asks each source about at most, so a
	// large collection is spread over many nights.
	perRun = 25
	// renewAfter is how long an answer is kept (A-14); retryAfter when a
	// failed ask is tried again.
	renewAfter = 28 * 24 * time.Hour
	retryAfter = time.Hour
	// giveUp failures in a row take a source for gone until the next run.
	giveUp = 3
	// keptFound is how many similar artists are kept, more than are shown, as
	// some are watched or put aside later.
	keptFound = 300
	// playsFresh is how long read plays are not read again: the searches for
	// suggestions and concerts start in the same night.
	playsFresh = time.Hour
)

// Source names artists similar to one, the closest first.
type Source interface {
	Similar(ctx context.Context, artist model.Artist) ([]model.Artist, error)
}

// Named is a source and the service it is.
type Named struct {
	Name model.OutsideService
	Source
}

// Catalogue knows the releases of an artist.
type Catalogue interface {
	Discography(ctx context.Context, artistID string) ([]model.ReleaseGroup, error)
}

// Player knows what the owner heard, e.g. Navidrome.
type Player interface {
	Plays(ctx context.Context) ([]model.Played, error)
}

// Parts are what the service works with. Without sources it is switched off;
// a nil Player weighs artists by their albums.
type Parts struct {
	Store     *repos.Discover
	Watched   *repos.Watched
	Albums    *repos.Albums
	Sources   []Named
	Catalogue Catalogue
	Player    Player
	Queue     *jobs.Queue
}

// Service suggests music the collection lacks.
type Service struct {
	parts Parts

	playsMu sync.Mutex
	playsAt time.Time // of the last read that worked
}

// New returns the service.
func New(parts Parts) *Service { return &Service{parts: parts} }

// On says whether anything is looked for.
func (s *Service) On() bool { return len(s.parts.Sources) > 0 }

// Ask queues a run, unless one waits or runs, or nothing is looked for.
func (s *Service) Ask() error {
	if !s.On() || s.parts.Queue.Busy(runSearch, "") {
		return nil
	}
	return s.parts.Queue.Add(jobs.Job{Kind: runSearch, Run: func(ctx context.Context) error {
		return s.Run(ctx, time.Now())
	}})
}

// Run asks for what is due and works out the similar artists anew. A source
// that fails ends nothing: its old answers stay.
func (s *Service) Run(ctx context.Context, now time.Time) error {
	credits, err := s.parts.Albums.Credits()
	if err != nil {
		return err
	}
	if err := s.ReadPlays(ctx, now); err != nil {
		return err
	}
	seeds, err := s.seeds(credits)
	if err != nil {
		return err
	}

	for _, source := range s.parts.Sources {
		if err := s.askSource(ctx, source, seeds, now); err != nil {
			return err
		}
	}
	if err := s.askAlbums(ctx, seeds, now); err != nil {
		return err
	}
	return s.workOut(seeds, credits)
}

// ReadPlays keeps how often each artist was heard; when Navidrome fails, the
// last numbers stay. It also works while nothing is suggested, and reads once
// for callers close together.
func (s *Service) ReadPlays(ctx context.Context, now time.Time) error {
	s.playsMu.Lock()
	defer s.playsMu.Unlock()

	if s.parts.Player == nil {
		return s.parts.Store.SetPlays(nil)
	}
	if now.Sub(s.playsAt) < playsFresh {
		return nil
	}
	played, err := s.parts.Player.Plays(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		slog.Warn("read the plays", "err", err)
		return s.parts.Store.SetTrouble(model.ServiceNavidrome, model.TroubleAnswer)
	}

	plays := map[string]int{}
	for _, p := range played {
		plays[wrkit.TitleKey(p.Artist)] += p.Plays
	}
	if err := s.parts.Store.SetPlays(plays); err != nil {
		return err
	}
	s.playsAt = now
	return s.parts.Store.SetTrouble(model.ServiceNavidrome, model.TroubleNone)
}

// seeds are the artists of the library with an ID, the best liked first: by
// plays if any are known, else by albums.
func (s *Service) seeds(credits []model.Credit) ([]model.Seed, error) {
	plays, err := s.parts.Store.Plays()
	if err != nil {
		return nil, err
	}
	nobody := checks.NewArtists()
	albums := map[string]int{}
	names := map[string]string{}
	for _, c := range credits {
		if !musicbrainz.ValidID(c.ArtistID) || nobody.Has(model.Artist{ID: c.ArtistID, Name: c.Artist}) {
			continue
		}
		albums[c.ArtistID]++
		names[c.ArtistID] = c.Artist
	}

	out := make([]model.Seed, 0, len(albums))
	for id, n := range albums {
		if len(plays) > 0 {
			n = plays[wrkit.TitleKey(names[id])]
		}
		out = append(out, model.Seed{ID: id, Name: names[id], Weight: checks.Weight(n)})
	}
	slices.SortFunc(out, func(a, b model.Seed) int {
		return cmp.Or(cmp.Compare(b.Weight, a.Weight), strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// due picks whom to ask about now: never asked first, then the longest ago,
// each by weight.
func due(seeds []model.Seed, tried map[string]repos.Tried, now time.Time) []model.Seed {
	var out []model.Seed
	for _, seed := range seeds {
		last, ever := tried[seed.ID]
		wait := renewAfter
		if !last.OK {
			wait = retryAfter
		}
		if !ever || now.Sub(last.At) >= wait {
			out = append(out, seed)
		}
	}
	slices.SortStableFunc(out, func(a, b model.Seed) int { return tried[a.ID].At.Compare(tried[b.ID].At) })
	return out[:min(len(out), perRun)]
}

// asking asks a service about one artist; keep stores what it answered.
type asking func(seed model.Seed) (keep func() error, err error)

// askEach asks service about the picked, one after the other. A refused key or
// giveUp failures in a row end it for this run.
func (s *Service) askEach(ctx context.Context, service model.OutsideService, picked []model.Seed, now time.Time, ask asking) error {
	answered, inRow, trouble := false, 0, model.TroubleNone
	for _, seed := range picked {
		keep, err := ask(seed)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, model.ErrKeyRefused) {
			slog.Warn("the key of a source is refused", "source", service, "err", err)
			why := model.TroubleKey
			if errors.Is(err, model.ErrProRequired) {
				why = model.TroublePro
			}
			return s.parts.Store.SetTrouble(service, why)
		}
		if err != nil {
			slog.Warn("ask about an artist", "source", service, "artist", seed.Name, "err", err)
			if err := s.parts.Store.SetTried(service, seed.ID, repos.Tried{At: now}); err != nil {
				return err
			}
			trouble = model.TroubleAnswer
			if inRow++; inRow == giveUp {
				break
			}
			continue
		}
		if err := keep(); err != nil {
			return err
		}
		answered, inRow = true, 0
	}

	if len(picked) == 0 {
		return nil // what was last heard of it still counts
	}
	if answered && inRow < giveUp {
		trouble = model.TroubleNone
	}
	return s.parts.Store.SetTrouble(service, trouble)
}

// askSource asks one source for the artists similar to those due.
func (s *Service) askSource(ctx context.Context, source Named, seeds []model.Seed, now time.Time) error {
	tried, err := s.parts.Store.Tried(source.Name)
	if err != nil {
		return err
	}
	return s.askEach(ctx, source.Name, due(seeds, tried, now), now, func(seed model.Seed) (func() error, error) {
		artists, err := source.Similar(ctx, model.Artist{ID: seed.ID, Name: seed.Name})
		return func() error {
			return s.parts.Store.SetSimilar(source.Name, seed.ID, checkedIDs(artists), now)
		}, err
	})
}

// checkedIDs drops IDs that are none: a page links to them.
func checkedIDs(artists []model.Artist) []model.Artist {
	for i := range artists {
		if !musicbrainz.ValidID(artists[i].ID) {
			artists[i].ID = ""
		}
	}
	return artists
}

// askAlbums asks MusicBrainz for the releases of those due, into the lists
// the artist pages and the news share. Watched ones are asked there daily.
func (s *Service) askAlbums(ctx context.Context, seeds []model.Seed, now time.Time) error {
	pending, err := s.unlisted(seeds, now)
	if err != nil {
		return err
	}
	return s.askEach(ctx, model.ServiceMusicBrainz, pending, now, func(seed model.Seed) (func() error, error) {
		groups, err := s.parts.Catalogue.Discography(ctx, seed.ID)
		list := model.ListWhole
		if errors.Is(err, musicbrainz.ErrCut) {
			list, err = model.ListCut, nil
		}
		return func() error {
			return errors.Join(s.parts.Watched.SetGroups(seed.ID, groups, list, now),
				s.parts.Store.SetTried(model.ServiceMusicBrainz, seed.ID, repos.Tried{At: now, OK: true}))
		}, err
	})
}

// unlisted are the seeds whose releases are due.
func (s *Service) unlisted(seeds []model.Seed, now time.Time) ([]model.Seed, error) {
	tried, err := s.listed(now)
	return due(seeds, tried, now), err
}

// listed is when each artist was asked for the releases, by whomever.
func (s *Service) listed(now time.Time) (map[string]repos.Tried, error) {
	watched, err := s.parts.Watched.All()
	if err != nil {
		return nil, err
	}
	asked, err := s.parts.Watched.Asked()
	if err != nil {
		return nil, err
	}
	tried, err := s.parts.Store.Tried(model.ServiceMusicBrainz)
	if err != nil {
		return nil, err
	}

	// What the watch or an artist's page asked for counts too.
	for id, at := range asked {
		if at.After(tried[id].At) {
			tried[id] = repos.Tried{At: at, OK: true}
		}
	}
	for _, w := range watched {
		tried[w.ID] = repos.Tried{At: now, OK: true}
	}
	return tried, nil
}

// workOut adds up the stored answers.
func (s *Service) workOut(seeds []model.Seed, credits []model.Credit) error {
	there, err := s.there(credits)
	if err != nil {
		return err
	}
	hidden, err := s.parts.Store.Hidden()
	if err != nil {
		return err
	}
	answers, err := s.parts.Store.Similar()
	if err != nil {
		return err
	}
	found := checks.Similar(seeds, answers, there)
	// The hidden are left out when read, so they are back at once when shown
	// again; one more is kept for each, that they leave the others room.
	return s.parts.Store.SetFound(found[:min(len(found), keptFound+len(hidden))])
}

// there are the artists no suggestion may name: the watched ones and those of
// the library, each artist of a shared album too ("Ann & Bo": Ann, Bo).
func (s *Service) there(credits []model.Credit) (checks.Artists, error) {
	out := checks.NewArtists()
	for _, c := range credits {
		out.Add(c.ArtistID, c.Artist)
	}
	watched, err := s.parts.Watched.All()
	if err != nil {
		return out, err
	}
	for _, w := range watched {
		// A label or series of an artist's name is not the artist.
		if w.Kind == model.WatchArtist {
			out.Add(w.ID, w.Name)
		}
	}

	artists, err := s.parts.Albums.AlbumArtists()
	if err != nil {
		return out, err
	}
	for _, a := range artists {
		out.Add(a.ID, a.Name)
	}
	return out, nil
}

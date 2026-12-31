// Package concerts knows the announced concerts of the artists the owner cares
// about (#378): the watched ones and the most heard. It changes no music.
//
//	Ask ─► queue ─► Run ─► ReadPlays ─┬─► Ticketmaster: artist ─► ID ─► concerts ──┐
//	                                  └─► MusicBrainz: events of artists ─► places ┴─► kontor.db
//	Overview ◄── kontor.db ─► checks.Concerts: merged, within the circle
//
// The sources learn the names and IDs of the artists asked for. The place of
// the owner is asked of nobody: what is near is worked out here.
package concerts

import (
	"context"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
)

const (
	runSearch jobs.Kind = "concerts.search"

	// renewAfter is how long an answer counts; retryAfter when a failed ask is
	// tried again.
	renewAfter = 7 * 24 * time.Hour
	retryAfter = time.Hour
	// keepFor is how long rows of Ticketmaster stay without being renewed: its
	// terms allow a reasonable time only.
	keepFor = 14 * 24 * time.Hour
	// placesFor is how long a place of MusicBrainz is not asked for again.
	placesFor = 180 * 24 * time.Hour
	// mostHeard artists count besides the watched ones.
	mostHeard = 50
)

// Tickets sells tickets: Ticketmaster.
type Tickets interface {
	// Attraction is its ID of an artist, "" for none.
	Attraction(ctx context.Context, artist model.Artist) (string, error)
	Events(ctx context.Context, attraction string) ([]model.Concert, error)
}

// Events knows events and places: MusicBrainz.
type Events interface {
	Events(ctx context.Context, artistIDs []string, from time.Time) ([]model.Concert, error)
	Places(ctx context.Context, ids []string) ([]model.Venue, error)
}

// Parts are what the service works with. Without Where it is switched off;
// without Tickets, for lack of a key, MusicBrainz alone is asked. ReadPlays
// renews the plays the most heard are told by.
type Parts struct {
	Store       *repos.Concerts
	Watched     *repos.Watched
	Plays       *repos.Discover
	ReadPlays   func(ctx context.Context, now time.Time) error
	Albums      *repos.Albums
	MusicBrainz Events
	Tickets     Tickets
	Where       *settings.Concerts
	Queue       *jobs.Queue
}

// Service finds concerts.
type Service struct{ parts Parts }

// New returns the service.
func New(parts Parts) *Service { return &Service{parts: parts} }

// On says whether concerts are looked for.
func (s *Service) On() bool { return s.parts.Where != nil }

// Ask queues a run, unless one waits or runs, or nothing is looked for.
func (s *Service) Ask() error {
	if !s.On() || s.parts.Queue.Busy(runSearch, "") {
		return nil
	}
	return s.parts.Queue.Add(jobs.Job{Kind: runSearch, Run: func(ctx context.Context) error {
		return s.Run(ctx, time.Now())
	}})
}

// Run asks for the artists that are due. A source that fails ends nothing: its
// old answers stay.
func (s *Service) Run(ctx context.Context, now time.Time) error {
	if !s.On() {
		return nil
	}
	if err := s.Expire(now); err != nil {
		return err
	}
	if err := s.parts.ReadPlays(ctx, now); err != nil {
		return err
	}
	artists, err := s.artists()
	if err != nil {
		return err
	}
	if s.parts.Tickets != nil {
		if err := s.askTickets(ctx, artists, now); err != nil {
			return err
		}
	}
	return s.askEvents(ctx, artists, now)
}

// Expire forgets past concerts and what Ticketmaster told too long ago. It
// also runs without a search.
func (s *Service) Expire(now time.Time) error {
	if err := s.parts.Store.Expire(now.Add(-keepFor)); err != nil {
		return err
	}
	return s.parts.Store.DropPast(now.Format(model.DateFormat))
}

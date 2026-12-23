package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"kontor/internal/drivers/notify"
	"kontor/internal/i18n"
	"kontor/internal/model"
)

const (
	// language of the messages: no browser asks for them.
	language = i18n.German
	// maxLines is how many a message names; the rest are only counted.
	maxLines = 20
)

// Report keeps a sure release for an album that waited, and tells it soon.
// Each folder and release is told once, also after a restart (W-03).
func (s *Service) Report(hit model.Hit) error {
	if err := s.store.AddHit(hit); err != nil {
		return fmt.Errorf("keep a hit of the inbox: %w", err)
	}
	s.poke()
	return nil
}

// tell sends one message for the new releases and one for the hits of the
// inbox. What could not be sent is sent on a later pass.
func (s *Service) tell(ctx context.Context, now time.Time) error {
	if s.sender == nil {
		return nil
	}
	if err := s.tellNews(ctx, now); err != nil {
		return err
	}
	return s.tellHits(ctx, now)
}

func (s *Service) tellNews(ctx context.Context, now time.Time) error {
	credits, err := s.albums.Credits()
	if err != nil {
		return err
	}
	_, fresh, _, seen, err := s.news(credits, now)
	if err != nil {
		return err
	}

	var ids, lines []string
	for _, n := range fresh {
		if seen[n.Group.ID] != "" {
			continue
		}
		ids = append(ids, n.Group.ID)
		lines = append(lines, i18n.T(language, "watch.notify.release", strings.Join(n.Artists, ", "), n.Group.Title, n.Group.Type, n.Group.FirstDate))
	}
	if len(ids) == 0 || !s.send(ctx, "watch.notify.news", lines) {
		return nil
	}
	return s.store.SetSeen(ids, model.NewsTold, now)
}

func (s *Service) tellHits(ctx context.Context, now time.Time) error {
	hits, err := s.store.UntoldHits()
	if err != nil || len(hits) == 0 {
		return err
	}
	var lines []string
	for _, h := range hits {
		lines = append(lines, i18n.T(language, "watch.notify.hit", h.Artist, h.Title, h.Folder))
	}
	if !s.send(ctx, "watch.notify.hits", lines) {
		return nil
	}
	return s.store.SetHitsTold(hits, now)
}

// send says whether the message counts as sent. One that may have come does:
// the page shows what it named, while sending it again would not end. The
// sender's error holds no address.
func (s *Service) send(ctx context.Context, title string, lines []string) bool {
	if more := len(lines) - maxLines; more > 0 {
		lines = append(lines[:maxLines:maxLines], i18n.T(language, "watch.notify.more", more))
	}
	if err := s.sender.Send(ctx, i18n.T(language, title), strings.Join(lines, "\n")); err != nil {
		slog.Warn("send a message", "err", err)
		return errors.Is(err, notify.ErrUnsure)
	}
	return true
}

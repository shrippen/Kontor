package fetch

import (
	"context"
	"time"
)

// idleBeat is how often Still looks whether the plugins rest.
const idleBeat = 200 * time.Millisecond

// Still runs work once no plugin works, e.g. to put another version in its
// place. No download starts while it waits; those under way end first. work
// must be short: all else waits for it.
func (s *Service) Still(ctx context.Context, work func() error) error {
	s.mu.Lock()
	s.stills++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.stills--
		s.mu.Unlock()
		s.poke()
	}()

	for {
		if done, err := s.ifIdle(work); done {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(idleBeat):
		}
	}
}

// ifIdle runs work under the lock, so that nothing can start beside it.
func (s *Service) ifIdle(work func() error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loading || s.asking > 0 || len(s.running) > 0 {
		return false, nil
	}
	for _, src := range s.sources {
		if src.login.State == LoginRunning {
			return false, nil
		}
	}
	return true, work()
}

// Versions are the plugins that are there with what they call their version.
func (s *Service) Versions() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for name, src := range s.sources {
		out[name] = src.about.Version
	}
	return out
}

package watch

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"kontor/internal/model"
)

// ErrNoRelease means an artist has no such release, as far as it was asked.
var ErrNoRelease = errors.New("this artist has no such release")

// fetchNew hands the new releases of artists watched that way to the
// downloads, each once (B-02). Without a source they wait for a later pass:
// a download nobody can fetch would only lie there.
func (s *Service) fetchNew(now time.Time) error {
	if !s.getter.Ready() {
		return nil
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return err
	}
	_, fresh, _, _, err := s.news(credits, now)
	if err != nil {
		return err
	}

	for _, n := range fresh {
		if n.Fetched || n.By.Mode != model.WatchFetch {
			continue
		}
		if err := s.fetch(cmp.Or(n.Group.Artist, n.By.Name), n.Group, n.By.Quality, now); err != nil {
			return err
		}
	}
	return nil
}

// fetch queues a release and keeps that it did. In between, a crash fetches
// it twice at worst; the downloads see what the library has.
func (s *Service) fetch(artist string, g model.ReleaseGroup, quality model.Quality, now time.Time) error {
	if err := s.getter.Queue(artist, g.Title, quality); err != nil {
		return err
	}
	return s.store.SetFetched(g.ID, now)
}

// Fetch hands one release of an artist to the downloads, in the quality of
// the artist's profile if there is one. The owner may ask again.
func (s *Service) Fetch(artistID, groupID string) error {
	page, err := s.Discography(artistID)
	if err != nil {
		return err
	}
	quality := model.QualityLossless
	watched, err := s.store.All()
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(watched, func(w model.Watched) bool { return w.ID == artistID }); i >= 0 {
		quality = watched[i].Quality
	}

	for _, section := range page.Sections {
		for _, work := range section.Works {
			if work.Group.ID == groupID {
				return s.fetch(cmp.Or(work.Group.Artist, page.Name), work.Group, quality, time.Now())
			}
		}
	}
	return ErrNoRelease
}

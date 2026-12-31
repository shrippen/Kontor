// Package watch follows artists, labels and series on MusicBrainz and tells
// what is new (L-06, B-01 to B-05) and what the inbox found (W-03). It
// changes no music, so it runs while the library is read-only too.
//
//	Run ── every hour ──► read the favourites
//	 │                 └► Pass: ask who is due ─► hand over what is new
//	 │                                             └► send what is untold
//	 └─ AskSearch / AskReleases ─► queue ─► MusicBrainz
package watch

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/rounds"
)

const (
	runSearch   jobs.Kind = "watch.search"
	runReleases jobs.Kind = "watch.releases"

	// firstRun lets the server start in peace; then every beat looks who is
	// due, which is who was last asked maxAge ago.
	firstRun = time.Minute
	beat     = time.Hour
	maxAge   = 24 * time.Hour
	// retryAfter is when an artist that failed is asked again.
	retryAfter = 6 * time.Hour
)

var (
	// ErrID means the text is no MusicBrainz ID.
	ErrID = model.BadInput("not a MusicBrainz ID")
	// ErrSince means the day of a profile is none.
	ErrSince = model.BadInput("the day must be given like 2026-12-23")
	// ErrChoice means a mode or quality of a profile there is not.
	ErrChoice = model.BadInput("no such choice for new releases")
	// ErrQuery means a search without a name.
	ErrQuery = model.BadInput("a search needs a name")
)

// defaultKinds are what is watched for at first. A label or series is often
// one of soundtracks or compilations.
var defaultKinds = map[model.WatchKind][]string{
	model.WatchArtist: {model.KindAlbum, model.KindEP},
	model.WatchLabel:  {model.KindAlbum, model.KindEP, model.KindCompilation, model.KindSoundtrack},
	model.WatchSeries: {model.KindAlbum, model.KindEP, model.KindCompilation, model.KindSoundtrack},
}

// Catalogue is the service that knows artists, labels and series, and their
// releases.
type Catalogue interface {
	Artists(ctx context.Context, name string) ([]model.Artist, error)
	Discography(ctx context.Context, artistID string) ([]model.ReleaseGroup, error)
	Name(ctx context.Context, artistID string) (string, error)
	Labels(ctx context.Context, name string) ([]model.Artist, error)
	LabelReleases(ctx context.Context, id, since string) ([]model.ReleaseGroup, error)
	Series(ctx context.Context, name string) ([]model.Artist, error)
	SeriesGroups(ctx context.Context, id string) ([]model.ReleaseGroup, error)
}

// Sender delivers a message.
type Sender interface {
	Send(ctx context.Context, title, text string) error
}

// Getter fetches albums. It decides itself when, and asks its sources.
type Getter interface {
	// Ready says whether any source could fetch.
	Ready() bool
	// Resting says whether nothing may be fetched without the owner.
	Resting() (bool, error)
	// Queue returns the number of the download.
	Queue(artist, title string, quality model.Quality) (int64, error)
	Retry(download int64) error
}

// Favourites knows the artists the owner likes elsewhere, e.g. in Navidrome.
type Favourites interface {
	Favourites(ctx context.Context) ([]model.Artist, error)
}

// Service watches artists.
type Service struct {
	store  *repos.Watched
	albums *repos.Albums
	source Catalogue
	sender Sender // nil: no messages
	getter Getter
	likes  Favourites           // nil: none are known
	onPass func() (done func()) // nil: nobody asks, see OnPass

	queue *jobs.Queue   // the owner's requests, apart from those that change music
	wake  chan struct{} // runs a pass before its beat

	handing sync.Mutex // one hands releases to the downloads at a time

	mu     sync.Mutex         // guards all below
	failed map[string]failure // by artist, until asking works
	query  searchKey          // of the last search that was answered
	found  []model.Artist     // its answer
	liked  []model.Artist     // as last read
	unread error              // why reading them failed last, or nil
}

// failure is why and when asking for an artist failed last.
type failure struct {
	err error
	at  time.Time
}

// New returns the service. A nil sender sends nothing.
func New(store *repos.Watched, albums *repos.Albums, source Catalogue, sender Sender, getter Getter) *Service {
	return &Service{store: store, albums: albums, source: source, sender: sender, getter: getter, failed: map[string]failure{}, queue: jobs.New(), wake: make(chan struct{}, 1)}
}

// UseJobs has the owner's requests wait in queue, which Run serves.
func (s *Service) UseJobs(queue *jobs.Queue) {
	s.queue = queue
	s.resumes()
}

// UseFavourites has the suggestions name the artists the owner likes.
func (s *Service) UseFavourites(likes Favourites) { s.likes = likes }

// Run serves the owner's requests and makes the passes until ctx ends.
func (s *Service) Run(ctx context.Context) {
	served := make(chan struct{})
	go func() {
		defer close(served)
		s.queue.Serve(ctx)
	}()
	defer func() { <-served }()

	select {
	case <-ctx.Done():
		return
	case <-time.After(firstRun):
	case <-s.wake:
	}
	tick := time.NewTicker(beat)
	defer tick.Stop()
	s.readLikes(ctx)
	for {
		if err := s.toldPass(ctx); err != nil && ctx.Err() == nil {
			slog.Error("watch artists", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.readLikes(ctx)
		case <-s.wake:
		}
	}
}

// OnPass has begin told of each pass of Run, and its done once that is over.
// Call it before Run.
func (s *Service) OnPass(begin func() (done func())) { s.onPass = begin }

// toldPass is Pass as Run does it.
func (s *Service) toldPass(ctx context.Context) error {
	if s.onPass != nil {
		defer s.onPass()()
	}
	return s.Pass(ctx, time.Now())
}

// readLikes asks for the favourites; when that fails the last ones stay.
func (s *Service) readLikes(ctx context.Context) {
	if s.likes == nil {
		return
	}
	liked, err := s.likes.Favourites(ctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		slog.Warn("read the favourites", "err", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unread = err
	if err == nil {
		s.liked = liked
	}
}

// Pass asks for the releases of the artists that are due, has new ones
// fetched where the owner wants that, then sends what no message named yet.
// An artist that fails holds up no other, but once several failed in a row
// the rest waits for the next pass, not the messages.
func (s *Service) Pass(ctx context.Context, now time.Time) error {
	watched, err := s.store.All()
	if err != nil {
		return err
	}
	asked, err := s.store.Asked()
	if err != nil {
		return err
	}
	_, err = rounds.Each(watched, func(artist model.Watched) (rounds.Reply, error) {
		if now.Sub(asked[artist.ID]) < maxAge || now.Sub(s.failure(artist.ID).at) < retryAfter {
			return rounds.Skipped, nil
		}
		err := s.releases(ctx, artist.ID, now)
		if ctx.Err() != nil {
			return rounds.Failed, ctx.Err()
		}
		if err != nil {
			slog.Warn("ask for the releases of an artist", "artist", artist.Name, "id", artist.ID, "err", err)
		}
		if err == nil || errors.Is(err, musicbrainz.ErrCut) {
			return rounds.Answered, nil
		}
		return rounds.Failed, nil
	})
	if err != nil {
		return err
	}
	return errors.Join(s.fetchNew(now), s.tell(ctx, now))
}

// target is what is known of an ID to ask for: of one not watched, what it
// was when it last was, else an artist, whose page anyone may open. A label
// not watched is asked for from today.
func (s *Service) target(id string) (model.Watched, error) {
	watched, err := s.store.All()
	if err != nil {
		return model.Watched{}, err
	}
	if i := slices.IndexFunc(watched, func(w model.Watched) bool { return w.ID == id }); i >= 0 {
		return watched[i], nil
	}
	kept, err := s.store.Kept(id)
	return model.Watched{ID: id, Kind: kept.Kind, Since: time.Now().Format(model.DateFormat)}, err
}

// groups asks for the release groups of an artist, label or series.
func (s *Service) groups(ctx context.Context, of model.Watched) ([]model.ReleaseGroup, error) {
	switch id := of.ID; of.Kind {
	case model.WatchLabel:
		return s.source.LabelReleases(ctx, id, of.Since)
	case model.WatchSeries:
		return s.source.SeriesGroups(ctx, id)
	}
	return s.source.Discography(ctx, of.ID)
}

// releases asks for the release groups of an artist, label or series and
// keeps them, or why that failed. Of a list cut short it keeps both.
func (s *Service) releases(ctx context.Context, id string, now time.Time) error {
	of, err := s.target(id)
	if err != nil {
		return err
	}
	groups, err := s.groups(ctx, of)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil || errors.Is(err, musicbrainz.ErrCut) {
		list := model.ListWhole
		if err != nil {
			list = model.ListCut
		}
		err = errors.Join(err, s.store.SetGroups(id, groups, list, now), s.learnName(ctx, id))
		// The owner may have set an earlier day meanwhile.
		if again, failed := s.target(id); failed == nil && of.Kind == model.WatchLabel && again.Since < of.Since {
			if err := s.store.Reask(id); err != nil {
				return err
			}
			return s.releases(ctx, id, now)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failed, id)
	if err != nil {
		s.failed[id] = failure{err: err, at: now}
	}
	return err
}

// learnName asks how an artist is called that nothing here names: its page
// and the downloads need the name.
func (s *Service) learnName(ctx context.Context, id string) error {
	page, err := s.Discography(id)
	if err != nil || page.Name != id && !page.Lent {
		return err
	}
	name, err := s.source.Name(ctx, id)
	if err != nil {
		return err
	}
	return s.store.SetName(id, name)
}

// failure is the last one of an artist; none is empty.
func (s *Service) failure(id string) failure {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed[id]
}

// gaveUp is jobs.ErrGivenUp if the owner's request for the releases of this
// artist was given up after a restart. The pass by itself does not ask for it.
func (s *Service) gaveUp(id string) error {
	if err := s.queue.Err(runReleases, id); errors.Is(err, jobs.ErrGivenUp) {
		return err
	}
	return nil
}

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default: // a pass is due already
	}
}

// AskReleases queues asking for the releases of one artist, watched or not.
func (s *Service) AskReleases(id string) error {
	if !musicbrainz.ValidID(id) {
		return ErrID
	}
	if s.queue.Busy(runReleases, id) {
		return nil
	}
	return jobs.AddData(s.queue, runReleases, id, struct{}{}, s.releasesWork)
}

// releasesRun asks for the releases of one artist.
func (s *Service) releasesRun(id string) func(context.Context) error {
	return func(ctx context.Context) error {
		err := s.releases(ctx, id, time.Now())
		s.poke() // to tell what is new
		return err
	}
}

// searchKey is what a search looks for.
type searchKey struct {
	kind model.WatchKind
	name string
}

// job is the key of the search in the queue.
func (k searchKey) job() string { return string(k.kind) + " " + k.name }

func (s *Service) find(ctx context.Context, key searchKey) ([]model.Artist, error) {
	switch key.kind {
	case model.WatchLabel:
		return s.source.Labels(ctx, key.name)
	case model.WatchSeries:
		return s.source.Series(ctx, key.name)
	}
	return s.source.Artists(ctx, key.name)
}

// AskSearch queues a search for artists, labels or series by name.
func (s *Service) AskSearch(kind model.WatchKind, query string) error {
	key := searchKey{kind: kind, name: strings.TrimSpace(query)}
	if key.name == "" {
		return ErrQuery
	}
	if _, known := defaultKinds[kind]; !known {
		return ErrChoice
	}
	if s.queue.Busy(runSearch, key.job()) {
		return nil
	}
	return jobs.AddData(s.queue, runSearch, key.job(), wanted{Kind: key.kind, Name: key.name}, s.searchWork)
}

// searchRun does a search and keeps the answer.
func (s *Service) searchRun(key searchKey) func(context.Context) error {
	return func(ctx context.Context) error {
		found, err := s.find(ctx, key)
		if err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.query, s.found = key, found
		return nil
	}
}

// Search is where the search for a name stands. Only the last answer is
// kept.
type Search struct {
	Waiting bool
	Failed  error
	Done    bool
	Found   []model.Artist
}

// Searched says where the search for query stands.
func (s *Service) Searched(kind model.WatchKind, query string) Search {
	key := searchKey{kind: kind, name: strings.TrimSpace(query)}
	out := Search{Waiting: s.queue.Busy(runSearch, key.job()), Failed: s.queue.Err(runSearch, key.job())}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !out.Waiting && key.name != "" && s.query == key {
		out.Done, out.Found = true, s.found
	}
	return out
}

// ValidID says whether an artist or a release group can have this ID.
func ValidID(id string) bool { return musicbrainz.ValidID(id) }

// Watch starts to watch artists, labels or series, from today on, and asks
// for their releases soon. Of each only ID and name count.
func (s *Service) Watch(kind model.WatchKind, artists []model.Artist) error {
	kinds, known := defaultKinds[kind]
	if !known {
		return ErrChoice
	}
	for _, a := range artists {
		if !musicbrainz.ValidID(a.ID) {
			return ErrID
		}
	}
	now := time.Now()
	for _, a := range artists {
		name := a.Name
		if name == "" || name == a.ID { // from a page that did not know it yet
			kept, err := s.store.Kept(a.ID)
			if err != nil {
				return err
			}
			name = cmp.Or(kept.Name, a.ID)
		}
		if err := s.store.Add(model.Watched{ID: a.ID, Kind: kind, Name: name, Since: now.Format(model.DateFormat), Kinds: kinds, Added: now, Mode: model.WatchTell, Quality: model.QualityLossless}); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.failed, a.ID)
		s.mu.Unlock()
	}
	s.poke()
	return nil
}

// Unwatch stops watching an artist.
func (s *Service) Unwatch(id string) error { return s.store.Remove(id) }

// SetProfile changes what an artist is watched for; of artist, name and day
// of adding do not count.
func (s *Service) SetProfile(artist model.Watched) error {
	if _, err := time.Parse(model.DateFormat, artist.Since); err != nil {
		return ErrSince
	}
	if !slices.Contains(model.WatchModes, artist.Mode) || !slices.Contains(model.WatchQualities, artist.Quality) {
		return ErrChoice
	}
	if err := s.store.SetProfile(artist); err != nil {
		return err
	}
	s.poke() // more may be new now
	return nil
}

// Hide takes a release out of the news for good.
func (s *Service) Hide(groupID string) error {
	if !musicbrainz.ValidID(groupID) {
		return ErrID
	}
	return s.store.SetSeen([]string{groupID}, model.NewsHidden, time.Now())
}

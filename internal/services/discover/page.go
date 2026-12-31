package discover

import (
	"slices"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// shown is how many artists and albums the page lists.
	shown = 48
	// perArtist is how many albums of one artist, so that one does not fill
	// the page.
	perArtist = 3
)

// ErrSuggestion means a form names nothing that can be put aside.
var ErrSuggestion = model.BadInput("no such suggestion")

// Album is a missing album on the page.
type Album struct {
	model.Missing
	Got  model.DownloadState // of its download, "" without one
	Rest int                 // further ones of the artist, on their last shown
}

// Trouble is a source that could not be asked last time.
type Trouble struct {
	Source model.OutsideService
	Why    model.SourceTrouble
}

// Overview is what the page shows, and when it was asked.
type Overview struct {
	On        bool
	Searching bool
	Ran       bool      // a search has asked somebody
	Asked     time.Time // when a source was last asked, zero if never
	NoIDs     bool      // no artist of the library has a MusicBrainz ID
	NotAsked  int       // artists of the library nobody was asked about yet, see notAsked
	Artists   []model.Similar
	Albums    []Album
	Fewer     int // albums not listed
	Hidden    []model.Hidden
	Troubles  []Trouble
}

// Overview reads the suggestions from the database.
func (s *Service) Overview() (Overview, error) {
	// The queue first: a run that ends meanwhile must not leave the page
	// without its result.
	out := Overview{On: s.On(), Searching: s.parts.Queue.Busy(runSearch, "")}
	if !out.On {
		return out, nil
	}
	credits, err := s.parts.Albums.Credits()
	if err != nil {
		return out, err
	}
	seeds, err := s.seeds(credits)
	if err != nil {
		return out, err
	}
	out.NoIDs = len(seeds) == 0
	if out.Hidden, err = s.parts.Store.Hidden(); err != nil {
		return out, err
	}
	if out.Ran, out.Troubles, err = s.troubles(); err != nil {
		return out, err
	}
	if out.Asked, err = s.parts.Store.LastTried(); err != nil {
		return out, err
	}
	if out.NotAsked, err = s.notAsked(seeds, time.Now()); err != nil {
		return out, err
	}
	// Without an ID the page lists nothing, whatever was found before.
	if !out.NoIDs {
		if out.Artists, err = s.similar(credits, out.Hidden); err != nil {
			return out, err
		}
	}
	out.Albums, out.Fewer, err = s.missing(seeds, credits, out.Hidden, time.Now())
	return out, err
}

// notAsked counts the seeds that lack an ask for similar artists or for their
// releases: a run takes only perRun of them.
func (s *Service) notAsked(seeds []model.Seed, now time.Time) (int, error) {
	asked := map[string]bool{}
	for _, source := range s.parts.Sources {
		tried, err := s.parts.Store.Tried(source.Name)
		if err != nil {
			return 0, err
		}
		for seed := range tried {
			asked[seed] = true
		}
	}

	listed, err := s.listed(now)
	if err != nil {
		return 0, err
	}
	left := 0
	for _, seed := range seeds {
		if _, ok := listed[seed.ID]; !ok || !asked[seed.ID] {
			left++
		}
	}
	return left, nil
}

func (s *Service) troubles() (ran bool, out []Trouble, err error) {
	found, err := s.parts.Store.Troubles()
	if err != nil {
		return false, nil, err
	}
	// In the order they are asked. Navidrome only while it is set up.
	var sources []model.OutsideService
	if s.parts.Player != nil {
		sources = append(sources, model.ServiceNavidrome)
	}
	for _, source := range s.parts.Sources {
		sources = append(sources, source.Name)
	}
	sources = append(sources, model.ServiceMusicBrainz)
	for _, source := range sources {
		if why := found[source]; why != model.TroubleNone {
			out = append(out, Trouble{Source: source, Why: why})
		}
	}
	// The search for concerts asks Navidrome too (ReadPlays).
	delete(found, model.ServiceNavidrome)
	return len(found) > 0, out, nil
}

// similar is what was worked out, less what came in, is watched or was put
// aside since.
func (s *Service) similar(credits []model.Credit, hidden []model.Hidden) ([]model.Similar, error) {
	found, err := s.parts.Store.Found()
	if err != nil {
		return nil, err
	}
	there, err := s.there(credits)
	if err != nil {
		return nil, err
	}
	for _, h := range hidden {
		if h.Kind == model.HiddenArtist {
			there.Add(h.ID, h.Name)
		}
	}
	out := slices.DeleteFunc(found, func(f model.Similar) bool { return there.Has(f.Artist) })
	return out[:min(len(out), shown)], nil
}

// missing lists the albums the collection lacks of its artists.
func (s *Service) missing(seeds []model.Seed, credits []model.Credit, hidden []model.Hidden, now time.Time) (out []Album, fewer int, err error) {
	lists, err := s.parts.Watched.StudioAlbums()
	if err != nil {
		return nil, 0, err
	}
	owned, err := s.owned(credits)
	if err != nil {
		return nil, 0, err
	}
	// What is hidden here or in the news.
	seen, err := s.parts.Watched.Seen()
	if err != nil {
		return nil, 0, err
	}
	for id, state := range seen {
		owned.Groups[id] = owned.Groups[id] || state == model.NewsHidden
	}
	for _, h := range hidden {
		owned.Groups[h.ID] = owned.Groups[h.ID] || h.Kind == model.HiddenAlbum
	}
	fetched, err := s.parts.Watched.Fetched()
	if err != nil {
		return nil, 0, err
	}

	all := checks.Missing(lists, seeds, owned, now.Format(model.DateFormat))
	of := map[string]int{}
	listed := map[string]int{}
	last := map[string]int{} // place in out of the artist's last album
	for _, m := range all {
		of[m.ArtistID]++
		if listed[m.ArtistID] == perArtist || len(out) == shown {
			fewer++
			continue
		}
		listed[m.ArtistID]++
		last[m.ArtistID] = len(out)
		out = append(out, Album{Missing: m, Got: fetched[m.Group.ID].State})
	}
	for artist, i := range last {
		out[i].Rest = of[artist] - listed[artist]
	}
	return out, fewer, nil
}

// owned is what the library has, by release group and, for albums without
// one, by title, also without what stands in brackets.
func (s *Service) owned(credits []model.Credit) (checks.Collection, error) {
	out := checks.Collection{Groups: map[string]bool{}, Titles: map[string]bool{}}
	byName := map[string]string{}
	ids := map[string][]string{}   // by folder; several of a shared album
	names := map[string][]string{} // likewise, for one without an ID
	grouped := map[string]bool{}   // folders whose album has a release group
	for _, c := range credits {
		out.Groups[c.GroupID] = true
		grouped[c.Folder] = c.GroupID != ""
		if c.ArtistID != "" {
			byName[wrkit.TitleKey(c.Artist)] = c.ArtistID
		}
	}
	artists, err := s.parts.Albums.AlbumArtists()
	if err != nil {
		return out, err
	}
	for _, a := range artists {
		if a.ID != "" {
			ids[a.Folder] = append(ids[a.Folder], a.ID)
			continue
		}
		names[a.Folder] = append(names[a.Folder], a.Name)
	}
	err = s.parts.Albums.Names(func(folder, artist, title string) {
		// With a group only that counts: others may share the title.
		if grouped[folder] {
			return
		}
		of := ids[folder]
		if len(of) == 0 {
			for _, name := range append(names[folder], artist) {
				of = append(of, byName[wrkit.TitleKey(name)])
			}
		}
		for _, id := range of {
			out.Titles[checks.TitleOf(id, title)] = true
			// "Abbey Road (Remastered)" is "Abbey Road" too.
			out.Titles[checks.TitleOf(id, wrkit.BareAlbum(title))] = true
		}
	})
	return out, err
}

// Hide puts a suggestion aside for good.
func (s *Service) Hide(h model.Hidden) error {
	if !valid(h) {
		return ErrSuggestion
	}
	return s.parts.Store.Hide(h)
}

// Show takes that back.
func (s *Service) Show(h model.Hidden) error { return s.parts.Store.Show(h) }

// valid: an album has an ID; an artist an ID or else a name.
func valid(h model.Hidden) bool {
	switch h.Kind {
	case model.HiddenAlbum:
		return musicbrainz.ValidID(h.ID)
	case model.HiddenArtist:
		return musicbrainz.ValidID(h.ID) || h.ID == "" && h.Name != ""
	}
	return false
}

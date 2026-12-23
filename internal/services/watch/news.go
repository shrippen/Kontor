package watch

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"kontor/internal/checks"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
)

// suggestFrom is how many albums of an artist make a suggestion (B-01).
const suggestFrom = 3

// Profile is a watched artist on the page.
type Profile struct {
	model.Watched
	Asking bool
	Failed error
}

// Suggestion is an artist of the library that is not watched.
type Suggestion struct {
	ID     string
	Name   string
	Albums int
}

// Overview is what the page of the artists shows.
type Overview struct {
	Fresh       []model.News
	Announced   []model.News
	Watched     []Profile
	Suggestions []Suggestion // most albums first
	CanFetch    bool
}

// Overview reads the news, the watched artists and the suggestions.
func (s *Service) Overview() (Overview, error) {
	credits, err := s.albums.Credits()
	if err != nil {
		return Overview{}, err
	}
	watched, fresh, announced, _, err := s.news(credits, time.Now())
	if err != nil {
		return Overview{}, err
	}

	out := Overview{Fresh: fresh, Announced: announced, Suggestions: suggest(credits, watched), CanFetch: s.getter.Ready()}
	for _, w := range watched {
		out.Watched = append(out.Watched, Profile{Watched: w, Asking: s.queue.Busy(runReleases, w.ID), Failed: s.failure(w.ID).err})
	}
	return out, nil
}

// news reads what is new as of now, and what became of releases before.
func (s *Service) news(credits []model.Credit, now time.Time) (watched []model.Watched, fresh, announced []model.News, seen map[string]model.NewsState, err error) {
	if watched, err = s.store.All(); err != nil {
		return
	}
	groups, err := s.store.Recent()
	if err != nil {
		return
	}
	if seen, err = s.store.Seen(); err != nil {
		return
	}

	fetched, err := s.store.Fetched()
	if err != nil {
		return
	}

	known := checks.Known{Owned: owned(credits), Hidden: map[string]bool{}, Today: now.Format(model.DateFormat), Got: states(fetched)}
	for id, state := range seen {
		known.Hidden[id] = state == model.NewsHidden
	}
	fresh, announced = checks.News(watched, groups, known)
	return
}

// states is how each release handed to the downloads stands there.
func states(handed map[string]model.Handed) map[string]model.DownloadState {
	out := map[string]model.DownloadState{}
	for id, h := range handed {
		out[id] = h.State
	}
	return out
}

// owned is the folder of an album of the library by release group.
func owned(credits []model.Credit) map[string]string {
	out := map[string]string{}
	for _, c := range credits {
		if c.GroupID != "" && out[c.GroupID] == "" {
			out[c.GroupID] = c.Folder
		}
	}
	return out
}

// suggest names the album artists with enough albums that are not watched,
// those with the most first.
func suggest(credits []model.Credit, watched []model.Watched) []Suggestion {
	skip := map[string]bool{"": true, model.VariousArtistsID: true}
	for _, w := range watched {
		skip[w.ID] = true
	}
	found := map[string]*Suggestion{}
	for _, c := range credits {
		// A tag may hold two IDs in one value.
		if skip[c.ArtistID] || !musicbrainz.ValidID(c.ArtistID) {
			continue
		}
		if found[c.ArtistID] == nil {
			found[c.ArtistID] = &Suggestion{ID: c.ArtistID, Name: c.Artist}
		}
		found[c.ArtistID].Albums++
	}

	var out []Suggestion
	for _, s := range found {
		if s.Albums >= suggestFrom {
			out = append(out, *s)
		}
	}
	slices.SortFunc(out, func(a, b Suggestion) int {
		return cmp.Or(cmp.Compare(b.Albums, a.Albums), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

// Discography is the page of one artist (L-06).
type Discography struct {
	ID       string
	Name     string // the ID when nothing names the artist
	Watched  bool
	Asked    time.Time // zero: never
	Asking   bool
	Failed   error
	Sections []model.Section
	Have     int // of All releases, in the library
	All      int
	CanFetch bool
}

// Discography reads what is known of an artist's releases.
func (s *Service) Discography(id string) (Discography, error) {
	if !musicbrainz.ValidID(id) {
		return Discography{}, ErrID
	}
	name, err := s.store.Name(id)
	if err != nil {
		return Discography{}, err
	}
	out := Discography{ID: id, Name: cmp.Or(name, id), Asking: s.queue.Busy(runReleases, id), Failed: s.failure(id).err}
	groups, err := s.store.GroupsOf(id)
	if err != nil {
		return out, err
	}
	asked, err := s.store.Asked()
	if err != nil {
		return out, err
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return out, err
	}
	watched, err := s.store.All()
	if err != nil {
		return out, err
	}

	if i := slices.IndexFunc(credits, func(c model.Credit) bool { return c.ArtistID == id }); i >= 0 {
		out.Name = credits[i].Artist
	}
	if i := slices.IndexFunc(watched, func(w model.Watched) bool { return w.ID == id }); i >= 0 {
		out.Name, out.Watched = watched[i].Name, true
	}
	out.Asked, out.All = asked[id], len(groups)
	// A failure is forgotten on a restart, the number is not.
	if out.Failed == nil && len(groups) >= musicbrainz.MaxGroups {
		out.Failed = musicbrainz.ErrCut
	}
	fetched, err := s.store.Fetched()
	if err != nil {
		return out, err
	}
	out.Sections, out.Have = checks.Discography(groups, checks.Known{Owned: owned(credits), Got: states(fetched), Today: time.Now().Format(model.DateFormat)})
	out.CanFetch = s.getter.Ready() && out.Name != id // it is asked for by name
	return out, nil
}

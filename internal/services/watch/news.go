package watch

import (
	"cmp"
	"errors"
	"maps"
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
	Lack   Lack
}

// Lack says why not all releases of a watched artist are surely known.
type Lack string

const (
	LackNothing Lack = ""
	LackAnswer  Lack = "answer" // never asked so far
	LackFailed  Lack = "failed"
	LackLate    Lack = "late" // the last answer is too old, as Kontor was off
	LackRest    Lack = "rest" // MusicBrainz had more than is read
)

// Suggestion is an artist of the library or a favourite that is not watched.
type Suggestion struct {
	ID     string
	Name   string
	Albums int
	Liked  bool // a favourite of the owner
}

// Overview is what the page of the artists shows.
type Overview struct {
	Fresh       []model.News
	Announced   []model.News
	Watched     []Profile
	Unsure      int // of them, whose releases are not surely all known
	Undated     model.Undated
	Maybe       int          // of Announced: may be out by now
	Suggestions []Suggestion // the favourites first, then by albums
	Favourites  bool         // they are asked for
	Unread      error        // why that failed last, or nil
	CanFetch    bool
}

// Overview reads the news, the watched artists and the suggestions.
func (s *Service) Overview() (Overview, error) {
	// The queue first: a job that ends meanwhile must not leave the page
	// without its result.
	asking := map[string]bool{}
	for _, job := range s.queue.List() {
		if job.Kind == runReleases {
			asking[job.Key] = true
		}
	}
	s.mu.Lock()
	liked, unread, failed := s.liked, s.unread, maps.Clone(s.failed)
	s.mu.Unlock()

	// Then: an answer that comes meanwhile must not vouch for older rows.
	lacks, err := s.lacks(time.Now())
	if err != nil {
		return Overview{}, err
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return Overview{}, err
	}
	now := time.Now()
	watched, fresh, announced, err := s.shown(credits, now)
	if err != nil {
		return Overview{}, err
	}
	undated, err := s.undated()
	if err != nil {
		return Overview{}, err
	}

	out := Overview{Maybe: checks.Begun(announced, now.Format(model.DateFormat)), Fresh: fresh, Announced: announced, Undated: undated, Suggestions: suggest(credits, watched, liked), Favourites: s.likes != nil, Unread: unread, Unsure: len(lacks), CanFetch: s.getter.Ready()}
	for _, w := range watched {
		out.Watched = append(out.Watched, Profile{Watched: w, Asking: asking[w.ID], Failed: cmp.Or(failed[w.ID].err, s.gaveUp(w.ID)), Lack: lacks[w.ID]})
	}
	return out, nil
}

// Doubt is why "nothing new" may say too much.
type Doubt struct {
	Unasked bool // somebody watched was never asked
	Lacking bool // of somebody the answer failed, is old or is cut short
	Undated bool // releases without a date are lacking
	Unread  bool // none of this could be read
}

// Doubt reads what is in the way of "nothing new".
func (s *Service) Doubt() (Doubt, error) {
	lacks, err := s.lacks(time.Now())
	if err != nil {
		return Doubt{}, err
	}
	undated, err := s.undated()
	if err != nil {
		return Doubt{}, err
	}

	out := Doubt{Undated: len(undated.Groups) > 0}
	for _, lack := range lacks {
		out.Unasked = out.Unasked || lack == LackAnswer
		out.Lacking = out.Lacking || lack != LackAnswer
	}
	return out, nil
}

// lacks are the watched artists of whom something may be missing, and why.
func (s *Service) lacks(now time.Time) (map[string]Lack, error) {
	watched, err := s.store.All()
	if err != nil {
		return nil, err
	}
	asked, err := s.store.Asked()
	if err != nil {
		return nil, err
	}
	whole, err := s.store.Whole()
	if err != nil {
		return nil, err
	}

	out := map[string]Lack{}
	for _, w := range watched {
		failed := cmp.Or(s.failure(w.ID).err, s.gaveUp(w.ID))
		switch {
		case failed != nil && !errors.Is(failed, musicbrainz.ErrCut):
			out[w.ID] = LackFailed
		case asked[w.ID].IsZero():
			out[w.ID] = LackAnswer
		case !whole[w.ID]:
			out[w.ID] = LackRest
		case now.Sub(asked[w.ID]) > maxAge+retryAfter:
			out[w.ID] = LackLate
		}
	}
	return out, nil
}

// Fresh is how many releases Overview shows as new, and the newest of them.
func (s *Service) Fresh() (model.Count, error) {
	credits, err := s.albums.Credits()
	if err != nil {
		return model.Count{}, err
	}
	now := time.Now()
	_, fresh, announced, err := s.shown(credits, now)
	out := model.Count{All: len(fresh), Maybe: checks.Begun(announced, now.Format(model.DateFormat))}
	if len(fresh) > 0 {
		out.Latest = fresh[0].Group.Title
	}
	return out, err
}

// news is what is new as of now by each list's own dates, to tell and fetch,
// and what became of releases before.
func (s *Service) news(credits []model.Credit, now time.Time) (watched []model.Watched, fresh, announced []model.News, seen map[string]model.NewsState, err error) {
	watched, groups, seen, known, err := s.basis(credits, now)
	if err != nil {
		return
	}
	fresh, announced = checks.News(watched, groups, known)
	return
}

// shown is what is new as the pages tell it, see checks.ShownNews.
func (s *Service) shown(credits []model.Credit, now time.Time) (watched []model.Watched, fresh, announced []model.News, err error) {
	watched, groups, _, known, err := s.basis(credits, now)
	if err != nil {
		return
	}
	dates, err := s.store.Dates(groupIDs(slices.Collect(maps.Values(groups))...))
	if err != nil {
		return
	}
	fresh, announced = checks.ShownNews(watched, groups, known, dates)
	return
}

// groupIDs are the release groups in the lists.
func groupIDs(lists ...[]model.ReleaseGroup) []string {
	var out []string
	for _, list := range lists {
		for _, g := range list {
			out = append(out, g.ID)
		}
	}
	return out
}

// basis reads what news are picked from.
func (s *Service) basis(credits []model.Credit, now time.Time) (watched []model.Watched, groups map[string][]model.ReleaseGroup, seen map[string]model.NewsState, known checks.Known, err error) {
	if watched, err = s.store.All(); err != nil {
		return
	}
	if groups, err = s.store.Recent(); err != nil {
		return
	}
	if seen, err = s.store.Seen(); err != nil {
		return
	}
	fetched, err := s.store.Fetched()
	if err != nil {
		return
	}

	known = checks.Known{Owned: owned(credits), Hidden: map[string]bool{}, Today: now.Format(model.DateFormat), Got: states(fetched)}
	for id, state := range seen {
		known.Hidden[id] = state == model.NewsHidden
	}
	return
}

// undated reads the releases that only a date keeps from being new. It does
// without the albums: every start page asks.
func (s *Service) undated() (model.Undated, error) {
	watched, err := s.store.All()
	if err != nil {
		return model.Undated{}, err
	}
	groups, err := s.store.Undated()
	if err != nil {
		return model.Undated{}, err
	}
	return checks.Undated(watched, groups), nil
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

// suggest names the artists that are not watched and either a favourite or
// with enough albums, the favourites first, then those with the most.
func suggest(credits []model.Credit, watched []model.Watched, liked []model.Artist) []Suggestion {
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
	for _, artist := range withIDs(liked, credits) {
		if skip[artist.ID] {
			continue
		}
		if found[artist.ID] == nil {
			found[artist.ID] = &Suggestion{ID: artist.ID, Name: artist.Name}
		}
		found[artist.ID].Liked = true
	}

	var out []Suggestion
	for _, s := range found {
		if s.Liked || s.Albums >= suggestFrom {
			out = append(out, *s)
		}
	}
	slices.SortFunc(out, func(a, b Suggestion) int {
		if a.Liked != b.Liked {
			if a.Liked {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.Albums, a.Albums), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

// withIDs gives favourites without an ID the one the library has for their
// name. Who has none there, or several, is left out.
func withIDs(liked []model.Artist, credits []model.Credit) []model.Artist {
	const several = "-"
	byName := map[string]string{}
	for _, c := range credits {
		if !musicbrainz.ValidID(c.ArtistID) {
			continue
		}
		name := strings.ToLower(c.Artist)
		if known := byName[name]; known != "" && known != c.ArtistID {
			byName[name] = several
			continue
		}
		byName[name] = c.ArtistID
	}

	var out []model.Artist
	for _, artist := range liked {
		artist.ID = cmp.Or(artist.ID, byName[strings.ToLower(artist.Name)])
		if musicbrainz.ValidID(artist.ID) {
			out = append(out, artist)
		}
	}
	return out
}

// Discography is the page of one artist (L-06), watched label or series.
type Discography struct {
	ID       string
	Name     string // the ID when nothing names the artist
	Lent     bool   // only a suggestion names it, and that goes
	Watched  bool
	Kind     model.WatchKind // artist unless it is or was watched as another
	Since    string          // of a watched label: the year the list begins
	Asked    time.Time       // zero: never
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
	// The queue first, as in Overview.
	asking, failed := s.queue.Busy(runReleases, id), cmp.Or(s.failure(id).err, s.gaveUp(id))
	kept, err := s.store.Kept(id)
	if err != nil {
		return Discography{}, err
	}
	out := Discography{ID: id, Name: cmp.Or(kept.Name, id), Lent: kept.Lent, Kind: kept.Kind, Asked: kept.Asked, Asking: asking, Failed: failed}
	groups, err := s.store.GroupsOf(id)
	if err != nil {
		return out, err
	}
	dates, err := s.store.Dates(groupIDs(groups))
	if err != nil {
		return out, err
	}
	checks.Lend(groups, dates)
	credits, err := s.albums.Credits()
	if err != nil {
		return out, err
	}
	watched, err := s.store.All()
	if err != nil {
		return out, err
	}

	if i := slices.IndexFunc(credits, func(c model.Credit) bool { return c.ArtistID == id }); i >= 0 {
		out.Name, out.Lent = credits[i].Artist, false
	}
	if i := slices.IndexFunc(watched, func(w model.Watched) bool { return w.ID == id }); i >= 0 {
		out.Name, out.Lent, out.Watched, out.Kind = watched[i].Name, false, true, watched[i].Kind
		if out.Kind == model.WatchLabel {
			out.Since = watched[i].Since[:len("2006")] // MusicBrainz is asked for the whole year
		}
	}
	out.All = len(groups)
	// A failure is forgotten on a restart, this is not.
	if out.Failed == nil && kept.List == model.ListCut {
		out.Failed = musicbrainz.ErrCut
	}
	fetched, err := s.store.Fetched()
	if err != nil {
		return out, err
	}
	out.Sections, out.Have = checks.Discography(groups, checks.Known{Owned: owned(credits), Got: states(fetched), Today: time.Now().Format(model.DateFormat)})
	out.CanFetch = s.getter.Ready() && out.Name != id // it is asked for by name
	if err := s.markDateless(out.Sections); err != nil {
		return out, err
	}
	return out, s.color(out.Sections)
}

// markDateless marks the works the news count as lacking a date.
func (s *Service) markDateless(sections []model.Section) error {
	undated, err := s.undated()
	if err != nil {
		return err
	}
	for _, section := range sections {
		for i := range section.Works {
			section.Works[i].Dateless = undated.Groups[section.Works[i].Group.ID]
		}
	}
	return nil
}

// Sure says whether what the page does not list is surely not there.
func (d Discography) Sure() bool { return !d.Asked.IsZero() && d.Failed == nil }

// color adds the colours of the covers that are there.
func (s *Service) color(sections []model.Section) error {
	var folders []string
	for _, section := range sections {
		for _, work := range section.Works {
			if work.Folder != "" {
				folders = append(folders, work.Folder)
			}
		}
	}
	colors, err := s.albums.Colors(folders)
	if err != nil {
		return err
	}

	for _, section := range sections {
		for i := range section.Works {
			section.Works[i].Color = colors[section.Works[i].Folder]
		}
	}
	return nil
}

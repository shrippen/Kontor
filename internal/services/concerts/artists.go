package concerts

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/checks"
	"kontor/internal/drivers/musicbrainz"
	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// artist is one whose concerts are wanted, and why.
type artist struct {
	ID      string // of MusicBrainz
	Name    string
	Watched bool
	Heard   bool
}

// artists are the watched ones and then the most heard of the library, each
// with an ID.
func (s *Service) artists() ([]artist, error) {
	nobody := checks.NewArtists()
	counts := func(id, name string) bool {
		return musicbrainz.ValidID(id) && !nobody.Has(model.Artist{ID: id, Name: name})
	}

	watched, err := s.parts.Watched.All()
	if err != nil {
		return nil, err
	}
	var out []artist
	at := map[string]int{}
	for _, w := range watched {
		if w.Kind == model.WatchArtist && counts(w.ID, w.Name) {
			at[w.ID] = len(out)
			out = append(out, artist{ID: w.ID, Name: w.Name, Watched: true})
		}
	}

	heard, err := s.heard(counts)
	if err != nil {
		return nil, err
	}
	for _, h := range heard {
		if i, ok := at[h.ID]; ok {
			out[i].Heard = true
			continue
		}
		out = append(out, h)
	}
	return out, nil
}

// heard are the artists of the library played most, by the plays the search
// for suggestions read from Navidrome.
func (s *Service) heard(counts func(id, name string) bool) ([]artist, error) {
	plays, err := s.parts.Plays.Plays()
	if err != nil || len(plays) == 0 {
		return nil, err
	}
	credits, err := s.parts.Albums.Credits()
	if err != nil {
		return nil, err
	}

	names := map[string]string{}
	for _, c := range credits {
		if counts(c.ArtistID, c.Artist) && plays[wrkit.TitleKey(c.Artist)] > 0 {
			names[c.ArtistID] = c.Artist
		}
	}
	out := make([]artist, 0, len(names))
	for id, name := range names {
		out = append(out, artist{ID: id, Name: name, Heard: true})
	}
	slices.SortFunc(out, func(a, b artist) int {
		return cmp.Or(cmp.Compare(plays[wrkit.TitleKey(b.Name)], plays[wrkit.TitleKey(a.Name)]), strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return out[:min(len(out), mostHeard)], nil
}

package library

import (
	"cmp"
	"slices"

	"kontor/internal/model"
)

// ByArtist is an artist as the catalogue has it: with the MusicBrainz IDs its
// albums name, none or, for namesakes, several.
type ByArtist struct {
	Name   string
	IDs    []string
	Albums []model.Card // newest first

	// Namesakes tell the IDs apart, if there are several.
	Namesakes []Namesake
}

// Namesake is one of several artists of a name, with an album of it.
type Namesake struct{ ID, Album string }

// ByID returns the albums of an artist: those that name its ID, those that
// name none and are by the same name, unless namesakes share that, and those in
// the folders its discography found. name is for an artist no album names.
func (s *Service) ByID(id, name string, found []string) (ByArtist, error) {
	credits, err := s.albums.Credits()
	if err != nil {
		return ByArtist{}, err
	}
	out := ByArtist{Name: name, IDs: []string{id}}
	if i := slices.IndexFunc(credits, func(c model.Credit) bool { return c.ArtistID == id }); i >= 0 {
		out.Name = credits[i].Artist
	}
	named := namedSo(credits, out.Name)
	alone := !slices.ContainsFunc(idsOf(named), func(other string) bool { return other != id })

	folders := map[string]bool{}
	for _, folder := range found {
		folders[folder] = true
	}
	for _, c := range credits {
		if c.ArtistID == id {
			folders[c.Folder] = true
		}
	}
	for _, c := range named {
		if alone && !model.ValidMBID(c.ArtistID) {
			folders[c.Folder] = true
		}
	}
	return out, s.albumsIn(&out, folders)
}

// ByName returns the albums of all artists of a name; ErrNoArtist without any.
func (s *Service) ByName(name string) (ByArtist, error) {
	credits, err := s.albums.Credits()
	if err != nil {
		return ByArtist{}, err
	}
	named := namedSo(credits, name)
	if name == "" || len(named) == 0 {
		return ByArtist{}, ErrNoArtist
	}
	out := ByArtist{Name: named[0].Artist, IDs: idsOf(named)}
	folders := map[string]bool{}
	for _, c := range named {
		folders[c.Folder] = true
	}
	if err := s.albumsIn(&out, folders); err != nil || len(out.IDs) < 2 {
		return out, err
	}
	for _, id := range out.IDs {
		at := slices.IndexFunc(named, func(c model.Credit) bool { return c.ArtistID == id })
		album := slices.IndexFunc(out.Albums, func(c model.Card) bool { return c.Folder == named[at].Folder })
		if album < 0 {
			continue // gone since the names were read
		}
		out.Namesakes = append(out.Namesakes, Namesake{ID: id, Album: out.Albums[album].Title})
	}
	return out, nil
}

func namedSo(credits []model.Credit, name string) []model.Credit {
	var out []model.Credit
	for _, c := range credits {
		if model.SameAnyCase(c.Artist, name) {
			out = append(out, c)
		}
	}
	return out
}

// idsOf are the IDs the credits name, each once. Various Artists is nobody.
func idsOf(credits []model.Credit) []string {
	var out []string
	for _, c := range credits {
		if model.ValidMBID(c.ArtistID) && c.ArtistID != model.VariousArtistsID && !slices.Contains(out, c.ArtistID) {
			out = append(out, c.ArtistID)
		}
	}
	return out
}

func (s *Service) albumsIn(out *ByArtist, folders map[string]bool) error {
	cards, err := s.Cards()
	if err != nil {
		return err
	}
	for _, c := range cards {
		if folders[c.Folder] {
			out.Albums = append(out.Albums, c)
		}
	}
	slices.SortFunc(out.Albums, func(a, b model.Card) int {
		return cmp.Or(cmp.Compare(b.Year, a.Year), cmp.Compare(a.Title, b.Title), cmp.Compare(a.Folder, b.Folder))
	})
	return nil
}

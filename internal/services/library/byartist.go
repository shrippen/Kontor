package library

import (
	"cmp"
	"slices"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// ByArtist is an artist as the catalogue has it: with the MusicBrainz IDs its
// albums name, none or, for namesakes, several.
type ByArtist struct {
	Name   string
	IDs    []string
	Albums []model.Card // newest first

	// Namesakes tell the IDs apart, if there are several.
	Namesakes []Namesake

	// Various is true if an album names Various Artists, whatever the tags
	// call them: that is nobody to look for.
	Various bool

	titles map[string]string // folder by title, of the albums without a release group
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
	// An artist may be spelled in several ways: "Guns N' Roses", "Guns N’ Roses".
	names := spellingsOf(credits, id)
	if len(names) > 0 {
		out.Name = names[0]
	}
	named := namedSo(credits, append(names, out.Name)...)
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
	return out, s.albumsIn(&out, folders, credits)
}

// Fill gives the works that are there by their title alone, as the album names
// no release group, the folder of it, and counts them.
func (b ByArtist) Fill(sections []model.Section) ([]model.Section, int) {
	out, found := slices.Clone(sections), 0
	for i := range out {
		out[i].Works = slices.Clone(out[i].Works)
		for j := range out[i].Works {
			work := &out[i].Works[j]
			if folder := b.titles[wrkit.TitleKey(work.Group.Title)]; work.Folder == "" && folder != "" {
				work.Folder = folder
				found++
			}
		}
	}
	return out, found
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
	if err := s.albumsIn(&out, folders, credits); err != nil || len(out.IDs) < 2 {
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

// spellingsOf are the names the albums with an ID give its artist.
func spellingsOf(credits []model.Credit, id string) []string {
	var out []string
	for _, c := range credits {
		if c.ArtistID == id && c.Artist != "" && !slices.Contains(out, c.Artist) {
			out = append(out, c.Artist)
		}
	}
	return out
}

// namedSo are the credits with one of the names; an empty one is none.
func namedSo(credits []model.Credit, names ...string) []model.Credit {
	var out []model.Credit
	for _, c := range credits {
		if c.Artist != "" && slices.ContainsFunc(names, func(name string) bool { return model.SameAnyCase(c.Artist, name) }) {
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

// albumsIn puts the albums in the folders into out.
func (s *Service) albumsIn(out *ByArtist, folders map[string]bool, credits []model.Credit) error {
	out.titles = map[string]string{}
	grouped := map[string]bool{}
	for _, c := range credits {
		grouped[c.Folder] = c.GroupID != ""
		out.Various = out.Various || folders[c.Folder] && c.ArtistID == model.VariousArtistsID
	}
	cards, err := s.Cards()
	if err != nil {
		return err
	}
	for _, c := range cards {
		if !folders[c.Folder] {
			continue
		}
		out.Albums = append(out.Albums, c)
		if grouped[c.Folder] {
			continue
		}
		// "Abbey Road (Remastered)" is "Abbey Road" too.
		for _, title := range []string{c.Title, wrkit.BareAlbum(c.Title)} {
			if key := wrkit.TitleKey(title); key != "" {
				out.titles[key] = c.Folder
			}
		}
	}
	slices.SortFunc(out.Albums, func(a, b model.Card) int {
		return cmp.Or(cmp.Compare(b.Year, a.Year), cmp.Compare(a.Title, b.Title), cmp.Compare(a.Folder, b.Folder))
	})
	return nil
}

package library

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/model"
)

// ArtistHit is an artist the search from anywhere found; ID is its
// MusicBrainz ID, "" if no album of it names one or they name several.
type ArtistHit struct{ Name, ID string }

// Hits is what the search from anywhere found in the music.
type Hits struct {
	Albums  []model.Card // of which only folder, names and year are set
	Artists []ArtistHit

	// How many there are of each, shown or not.
	AlbumCount, ArtistCount int
}

// Quick returns at most count albums and artists for what was typed: one named
// just so first, then those that begin with it; of the albums, those whose
// title does before those whose artist does. Blank text finds nothing. It matches as the search of the
// library's wall does.
func (s *Service) Quick(text string, count int) (Hits, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Hits{}, nil
	}
	cards, err := s.albums.Titles()
	if err != nil {
		return Hits{}, err
	}
	credits, err := s.albums.Credits()
	if err != nil {
		return Hits{}, err
	}

	lower := strings.ToLower(text)
	begins := func(name string) bool { return strings.HasPrefix(strings.ToLower(name), lower) }
	albums := Find(cards, Query{Text: text, Order: byArtist})
	artists := artistsWith(credits, lower)
	return Hits{
		AlbumCount: len(albums), ArtistCount: len(artists),
		Albums: model.Ranked(albums, count,
			func(c model.Card) bool { return strings.EqualFold(c.Title, text) },
			func(c model.Card) bool { return begins(c.Title) },
			func(c model.Card) bool { return begins(c.Artist) }),
		Artists: model.Ranked(artists, count,
			func(a ArtistHit) bool { return strings.EqualFold(a.Name, text) },
			func(a ArtistHit) bool { return begins(a.Name) }),
	}, nil
}

// artistsWith returns each artist whose name holds lower once, by name. Two
// ways of writing it in another case are one.
func artistsWith(credits []model.Credit, lower string) []ArtistHit {
	found := map[string]ArtistHit{}
	several := map[string]bool{} // names that stand for more than one ID
	for _, c := range credits {
		key := strings.ToLower(c.Artist)
		if c.Artist == "" || !strings.Contains(key, lower) {
			continue
		}
		hit, known := found[key]
		if !known {
			hit.Name = c.Artist
		}
		several[key] = several[key] || (hit.ID != "" && c.ArtistID != "" && hit.ID != c.ArtistID)
		hit.ID = cmp.Or(hit.ID, c.ArtistID)
		found[key] = hit
	}

	out := make([]ArtistHit, 0, len(found))
	for key, hit := range found {
		if several[key] {
			hit.ID = ""
		}
		out = append(out, hit)
	}
	slices.SortFunc(out, func(a, b ArtistHit) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	return out
}

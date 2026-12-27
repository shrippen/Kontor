package library

import (
	"cmp"
	"slices"
	"strings"

	"kontor/internal/model"
)

// ArtistHit is an artist the search from anywhere found; ID is its
// MusicBrainz ID, "" if no album of it names one.
type ArtistHit struct{ Name, ID string }

// Hits is what the search from anywhere found in the music.
type Hits struct {
	Albums  []model.Card // of which only folder, names and year are set
	Artists []ArtistHit
}

// Quick returns at most count albums and artists for what was typed, those
// that begin with it first; of the albums, those whose title does before those
// whose artist does. Blank text finds nothing. It matches as the search of the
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
	albums := model.Ranked(Find(cards, Query{Text: text, Order: byArtist}), count,
		func(c model.Card) bool { return begins(c.Title) },
		func(c model.Card) bool { return begins(c.Artist) })
	artists := model.Ranked(artistsWith(credits, lower), count,
		func(a ArtistHit) bool { return begins(a.Name) })
	return Hits{Albums: albums, Artists: artists}, nil
}

// artistsWith returns each artist whose name holds lower once, by name. Two
// ways of writing it in another case are one.
func artistsWith(credits []model.Credit, lower string) []ArtistHit {
	found := map[string]ArtistHit{}
	for _, c := range credits {
		key := strings.ToLower(c.Artist)
		if c.Artist == "" || !strings.Contains(key, lower) {
			continue
		}
		hit, known := found[key]
		if !known {
			hit.Name = c.Artist
		}
		hit.ID = cmp.Or(hit.ID, c.ArtistID)
		found[key] = hit
	}

	out := make([]ArtistHit, 0, len(found))
	for _, hit := range found {
		out = append(out, hit)
	}
	slices.SortFunc(out, func(a, b ArtistHit) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	})
	return out
}

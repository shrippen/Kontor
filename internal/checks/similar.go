package checks

// Which artists and albums the collection lacks (#285).
//
//	seeds (weight) ─┐
//	answers ────────┼─► Similar ─► best first, each with the seeds behind it
//	there already ──┘

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

const (
	// rankHalf is the rank that counts half as much as the first. Ranks, not
	// the sources' own scores: those cannot be compared.
	rankHalf = 10.0
	// namedBecause is how many seeds a suggestion names.
	namedBecause = 3
	// weightFloor keeps the weight of an artist never heard above zero.
	weightFloor = 2
)

// special are MusicBrainz' artists that stand for none or many.
var special = []string{model.VariousArtistsID,
	"125ec42a-7229-4250-afc5-e057484327fe", // [unknown]
	"eec63d3c-3b81-4ad4-b1e4-7c147d4d2b61", // [no artist]
}

var specialNames = []string{"various artists", "various", "verschiedene interpreten", "unknown", "unknown artist"}

// Weight is how much an artist counts who was heard n times, or has n
// albums. It is damped: 100 times as often is not 100 times as much.
func Weight(n int) float64 { return math.Log(float64(n + weightFloor)) }

// Artists is a set of artists, found by ID or name.
type Artists struct{ ids, names map[string]bool }

// NewArtists holds at first only what is no artist at all.
func NewArtists() Artists {
	out := Artists{ids: map[string]bool{}, names: map[string]bool{}}
	for _, id := range special {
		out.ids[id] = true
	}
	for _, name := range specialNames {
		out.names[wrkit.TitleKey(name)] = true
	}
	return out
}

// Add puts an artist in; either of ID and name may be "".
func (a Artists) Add(id, name string) {
	if id != "" {
		a.ids[id] = true
	}
	if name != "" {
		a.names[wrkit.TitleKey(name)] = true
	}
}

// Has says whether the artist is in, by ID or by name.
func (a Artists) Has(artist model.Artist) bool {
	return artist.ID != "" && a.ids[artist.ID] || a.names[wrkit.TitleKey(artist.Name)]
}

// candidate is one artist while the answers are added up.
type candidate struct {
	artist model.Artist
	score  float64
	by     map[string]float64 // by the name of the seed
}

// Similar adds up what the sources named: each mention counts the weight of
// its seed, less the further down it stands. So several seeds and several
// sources lift an artist. Those in there are left out.
//
//	ListenBrainz: A ─► X (id), Y     Deezer: A ─► "x"; B ─► "X"
//	=> X because of A and B, before Y
func Similar(seeds []model.Seed, answers []model.SimilarAnswer, there Artists) []model.Similar {
	of := map[string]model.Seed{}
	for _, seed := range seeds {
		of[seed.ID] = seed
	}
	ids := idsByName(answers)

	found := map[string]*candidate{}
	for _, answer := range answers {
		seed, ok := of[answer.Seed]
		if !ok {
			continue // no longer in the collection
		}
		for rank, artist := range answer.Artists {
			key, artist, ok := identify(artist, ids)
			if !ok || there.Has(artist) {
				continue
			}
			c := found[key]
			if c == nil {
				c = &candidate{artist: artist, by: map[string]float64{}}
				found[key] = c
			}
			share := seed.Weight * rankHalf / (rankHalf + float64(rank))
			c.score += share
			c.by[seed.Name] += share
		}
	}
	return ranked(found)
}

// idsByName are the IDs the sources know for each name.
func idsByName(answers []model.SimilarAnswer) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, answer := range answers {
		for _, artist := range answer.Artists {
			if artist.ID == "" {
				continue
			}
			name := wrkit.TitleKey(artist.Name)
			if out[name] == nil {
				out[name] = map[string]bool{}
			}
			out[name][artist.ID] = true
		}
	}
	return out
}

// identify says which candidate a mention belongs to. A name without ID takes
// the one ID known for it; of namesakes nobody can tell which is meant.
func identify(artist model.Artist, ids map[string]map[string]bool) (string, model.Artist, bool) {
	if artist.ID != "" {
		return artist.ID, artist, true
	}
	name := wrkit.TitleKey(artist.Name)
	switch known := slices.Collect(maps.Keys(ids[name])); len(known) {
	case 0:
		return "name:" + name, artist, name != ""
	case 1:
		artist.ID = known[0]
		return artist.ID, artist, true
	}
	return "", artist, false
}

func ranked(found map[string]*candidate) []model.Similar {
	keys := slices.SortedFunc(maps.Keys(found), func(a, b string) int {
		return cmp.Or(cmp.Compare(found[b].score, found[a].score), strings.Compare(a, b))
	})

	out := make([]model.Similar, 0, len(keys))
	for _, key := range keys {
		c := found[key]
		because := slices.SortedFunc(maps.Keys(c.by), func(a, b string) int {
			return cmp.Or(cmp.Compare(c.by[b], c.by[a]), strings.Compare(a, b))
		})
		out = append(out, model.Similar{Artist: c.artist, Because: because[:min(len(because), namedBecause)]})
	}
	return out
}

// Collection is what the library has, to tell which albums it lacks.
type Collection struct {
	Groups map[string]bool // release group IDs
	Titles map[string]bool // by TitleOf, for albums without such an ID
}

// TitleOf is the key of an album of an artist.
func TitleOf(artistID, title string) string { return artistID + "/" + wrkit.TitleKey(title) }

// Missing lists the studio albums that are out and not owned, of the artists
// with a weight: the best liked artist first, then the newest. An album of
// two of them is listed once, with the better liked.
func Missing(lists map[string][]model.ReleaseGroup, artists []model.Seed, owned Collection, today string) []model.Missing {
	var out []model.Missing
	liked := slices.SortedStableFunc(slices.Values(artists), func(a, b model.Seed) int {
		return cmp.Or(cmp.Compare(b.Weight, a.Weight), strings.Compare(a.Name, b.Name))
	})

	listed := map[string]bool{}
	for _, artist := range liked {
		var lacking []model.ReleaseGroup
		for _, g := range lists[artist.ID] {
			studio := g.Type == model.KindAlbum && len(g.Secondary) == 0
			released := g.FirstDate != "" && !pending(g.FirstDate, today)
			if studio && released && !listed[g.ID] && !owned.Groups[g.ID] && !owned.Titles[TitleOf(artist.ID, g.Title)] {
				lacking = append(lacking, g)
				listed[g.ID] = true
			}
		}
		slices.SortFunc(lacking, func(a, b model.ReleaseGroup) int {
			return cmp.Or(strings.Compare(b.FirstDate, a.FirstDate), strings.Compare(a.Title, b.Title))
		})
		for _, g := range lacking {
			out = append(out, model.Missing{ArtistID: artist.ID, Artist: artist.Name, Group: g})
		}
	}
	return out
}

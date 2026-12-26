package prepare

import (
	"context"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// wider searches for an album its exact names did not find; the first step
// with an answer ends it:
//
//	"Fog (Remastered)" by "Shop" ─► "Fog" by "Shop"
//	                             ─► "Fog" by "Bo", the artist of most tracks
//	                             ─► "Fog" by anyone, with as many tracks
//
// What it finds may be another album of that name, so it is never sure.
func (p *Planner) wider(ctx context.Context, exact model.Query, tracks []model.Track, fresh Freshness) ([]model.Candidate, error) {
	bare := exact
	bare.Album = wrkit.BareAlbum(exact.Album)
	byTrack, anyone := bare, bare
	byTrack.Artist, anyone.Artist = mostly(tracks), ""

	asked := map[model.Query]bool{exact: true}
	for _, query := range []model.Query{bare, byTrack, anyone} {
		if asked[query] {
			continue
		}
		asked[query] = true
		found, err := p.releases(ctx, query, fresh)
		if err != nil {
			return nil, err
		}
		for i := range found {
			found[i].Wide = true
		}
		if len(found) > 0 {
			return found, nil
		}
	}
	return nil, nil
}

// mostly is the artist most of the tracks name, the first among equals.
func mostly(tracks []model.Track) string {
	count := map[string]int{}
	var most string
	for _, track := range tracks {
		artist := strings.TrimSpace(wrkit.Get(track.Tags, model.TagArtist))
		if artist == "" {
			continue
		}
		count[artist]++
		if count[artist] > count[most] {
			most = artist
		}
	}
	return most
}

package match

import (
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// albumKey is what the tags of one file say about its album; "" says
// nothing.
type albumKey struct {
	name, artist, release string
	tracks                int
}

// Albums sorts the tracks of a folder into the albums they belong to, in
// the order they first appear (E-12). Two tracks are one album unless
// both name a different MusicBrainz release, or a different album, or
// (the same album) a different album artist. An empty tag names nothing,
// so a track without album and release joins none and is not counted. The
// artist of the track and the disc do not matter: a sampler or a set of
// discs is one album. Albums of the same name are told apart by their
// album artist.
func Albums(tracks []model.Track) []model.Group {
	var groups []*albumKey
	for _, track := range tracks {
		key := albumKey{
			name:    strings.TrimSpace(wrkit.Get(track.Tags, model.TagAlbum)),
			artist:  strings.TrimSpace(wrkit.Get(track.Tags, model.TagAlbumArtist)),
			release: strings.TrimSpace(wrkit.Get(track.Tags, model.TagReleaseID)),
		}
		if key.name == "" && key.release == "" {
			continue
		}
		groups = join(groups, key)
	}

	out := make([]model.Group, len(groups))
	for i, g := range groups {
		out[i] = model.Group{Name: g.title(), Tracks: g.tracks}
		for _, other := range groups {
			if other != g && g.name != "" && strings.EqualFold(other.name, g.name) && g.artist != "" {
				out[i].Name = g.name + " – " + g.artist
			}
		}
	}
	return out
}

// join adds the track to the first album it fits, else starts one.
func join(groups []*albumKey, key albumKey) []*albumKey {
	for _, g := range groups {
		if !g.fits(key) {
			continue
		}

		// What the group lacked, the track tells.
		g.name = first(g.name, key.name)
		g.artist = first(g.artist, key.artist)
		g.release = first(g.release, key.release)
		g.tracks++
		return groups
	}
	key.tracks = 1
	return append(groups, &key)
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fits says whether a track with these tags can belong to the album: no
// tag of the two that both hold differs.
func (g *albumKey) fits(key albumKey) bool {
	return !differ(g.release, key.release) && !differ(g.name, key.name) && !differ(g.artist, key.artist)
}

// differ says whether both name something, and not the same (case aside).
func differ(a, b string) bool {
	return a != "" && b != "" && !strings.EqualFold(a, b)
}

// title is how the album is called: its name, else its release.
func (g *albumKey) title() string {
	return first(g.name, g.release)
}

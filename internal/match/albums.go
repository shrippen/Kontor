package match

import (
	"regexp"
	"strings"

	"kontor/internal/model"
	"kontor/internal/wrkit"
)

// Pieces of discSuffix: the word for a disc, its number (up to two
// digits, so a year stays; words and roman numerals after a space, so
// "Discone" stays) and a bracketed group that may follow.
const (
	discWord   = `(?:disc|disk|cd)`
	discNumber = `(?:[\s.]*\d{1,2}\b|[\s.]+(?:one|two|three|four|five|six|seven|eight|nine|ten|i|ii|iii|iv|v|vi|vii|viii|ix|x)\b)`
	discMore   = `(?:\s+of\s+\d{1,2}|\s*/\s*\d{1,2}|\s*[:\-–—,][^)\]]*)?`
	bracketed  = `\s*[(\[][^)\]]*[)\]]`
)

// discSuffix is a disc mark at the end of an album name, e.g. "X (Disc 1)",
// "X [CD 2]", "X (Disc 1 of 2)", "X (Disc 1: Early)", "X (Bonus Disc)",
// "X (Disc 1) [Remastered]", "X - Disc 3", "X CD1", "X Disc One".
var discSuffix = regexp.MustCompile(`(?i)(?:` +
	`\s*[(\[]\s*(?:bonus\s+)?` + discWord + `(?:` + discNumber + `|\s+[a-d]\b)?` + discMore + `\s*[)\]](?:` + bracketed + `)*` +
	`|(?:\s*[-–—:,]\s*|\s+)` + discWord + discNumber + `(?:\s+of\s+\d{1,2})?` +
	`)$`)

// albumTags is what one file says about its album; "" says nothing.
type albumTags struct {
	name    string // without a disc mark
	release string
}

// Albums sorts the tracks of a folder into the albums they belong to, in
// the order of their first track (E-12). Tracks are one album when they
// share a MusicBrainz release, or the name of the album (case, inner
// spaces and a disc mark aside) unless releases tell it twice. The album artist, the artist of the
// track and the disc do not tell albums apart: a false alarm is worse
// than a missed special case. An empty tag joins nothing, and a track
// without name and release is not counted. The result does not depend on
// the order of the tracks.
func Albums(tracks []model.Track) []model.Group {
	groups, _ := members(tracks)
	return groups
}

// members is Albums that also says which group each track is in, -1 for a
// track that is not counted.
func members(tracks []model.Track) ([]model.Group, []int) {
	var tags []albumTags
	var counted []int // the track of each entry of tags
	of := make([]int, len(tracks))
	for n, track := range tracks {
		of[n] = -1
		t := albumTags{
			name:    plainName(wrkit.Get(track.Tags, model.TagAlbum)),
			release: strings.TrimSpace(wrkit.Get(track.Tags, model.TagReleaseID)),
		}
		if t.name != "" || t.release != "" {
			tags = append(tags, t)
			counted = append(counted, n)
		}
	}

	// A name tells one album only if at most one release uses it: two
	// releases of one name are two albums, and a track without release
	// then joins its own group of that name.
	releases := map[string]map[string]bool{}
	for _, t := range tags {
		if releases[strings.ToLower(t.name)] == nil {
			releases[strings.ToLower(t.name)] = map[string]bool{}
		}
		if t.release != "" {
			releases[strings.ToLower(t.name)][t.release] = true
		}
	}

	// Union-find over the tracks: each joins the first one that shares
	// one of its keys.
	parent := make([]int, len(tags))
	byKey := map[string]int{}
	for i, t := range tags {
		parent[i] = i
		for _, key := range keys(t, len(releases[strings.ToLower(t.name)]) > 1) {
			j, ok := byKey[key]
			if !ok {
				byKey[key] = i
				continue
			}
			parent[root(parent, i)] = root(parent, j)
		}
	}

	// The group of the earliest track comes first, named by its first
	// track with a name.
	var groups []*group
	at := map[int]int{}
	for i, t := range tags {
		r := root(parent, i)
		index, ok := at[r]
		if !ok {
			index = len(groups)
			at[r] = index
			groups = append(groups, &group{})
		}
		of[counted[i]] = index
		g := groups[index]
		g.tracks++
		g.name = first(g.name, t.name)
		g.release = first(g.release, t.release)
	}
	return distinct(groups), of
}

type group struct {
	name, release string
	tracks        int
}

// keys are what ties a track to others: its release, and its name unless
// several releases share the name (then only tracks without release
// share it).
func keys(t albumTags, shared bool) []string {
	var out []string
	if t.release != "" {
		out = append(out, "r:"+t.release)
	}
	switch {
	case t.name == "":
	case !shared:
		out = append(out, "n:"+strings.ToLower(t.name))
	case t.release == "":
		out = append(out, "0:"+strings.ToLower(t.name))
	}
	return out
}

func root(parent []int, i int) int {
	for parent[i] != i {
		parent[i] = parent[parent[i]]
		i = parent[i]
	}
	return i
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// plainName is the album name with inner spaces joined and no disc mark.
func plainName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if plain := discSuffix.ReplaceAllString(name, ""); plain != "" {
		return plain
	}
	return name
}

// idLen is how much of a release id tells two albums of one name apart.
const idLen = 8

// distinct names the groups; one that shares its name with another gets
// the start of its release id.
func distinct(groups []*group) []model.Group {
	count := map[string]int{}
	for _, g := range groups {
		count[strings.ToLower(g.title())]++
	}

	out := make([]model.Group, len(groups))
	for i, g := range groups {
		out[i] = model.Group{Name: g.title(), Tracks: g.tracks}
		if count[strings.ToLower(g.title())] > 1 && g.release != "" {
			out[i].Name += " (" + g.release[:min(idLen, len(g.release))] + ")"
		}
	}
	return out
}

// title is how the album is called: its name, else its release.
func (g *group) title() string {
	return first(g.name, g.release)
}

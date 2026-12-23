package lastfm

import (
	"cmp"
	_ "embed"
	"slices"
	"strings"
	"unicode"
)

const (
	// minWeight is the weight a tag needs to count.
	minWeight = 10
	// maxGenres is how many genres an album gets at most.
	maxGenres = 5
)

// genreList is the names of the genres of MusicBrainz (CC0), one a line.
//
//go:embed genres.txt
var genreList string

// known maps the key of each genre to its name.
var known = func() map[string]string {
	out := map[string]string{}
	for name := range strings.Lines(genreList) {
		name = strings.TrimSpace(name)
		out[key(name)] = name
	}
	return out
}()

// key is what two spellings of a genre share: "Hip-Hop" and "hip hop".
func key(name string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "-", " ")
}

// genresOf picks the genres among the tags, the heaviest first: "seen live"
// and "90s" are none.
func genresOf(tags []tag) []string {
	slices.SortStableFunc(tags, func(a, b tag) int { return cmp.Compare(b.Count, a.Count) })

	var out []string
	seen := map[string]bool{}
	for _, t := range tags {
		if t.Count < minWeight || len(out) == maxGenres {
			break
		}
		k := key(t.Name)
		name, ok := known[k]
		if !ok || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, capitalised(name))
	}
	return out
}

// capitalised writes a genre as the library does: "Pop Punk", "Lo-Fi",
// "R&B", "Black 'n' Roll".
func capitalised(name string) string {
	start := true
	return strings.Map(func(r rune) rune {
		up := start
		start = strings.ContainsRune(" -&.", r)
		if up {
			return unicode.ToUpper(r)
		}
		return r
	}, name)
}

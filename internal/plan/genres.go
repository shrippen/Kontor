package plan

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// The owner's genre rules merge genres or leave them out. A genre is told
// without case and signs, and the rules are applied once:
//
//	map: {Pop Rock: Rock}, drop: [seen live]
//	"pop-rock", "Seen Live", "Rock" ─► Rock

// genreList is the list of genres some write beside the single one.
const genreList = "GENRES"

// genreTags hold genres.
var genreTags = []string{model.TagGenre, genreList}

// oneGenre are the formats that get a single genre: TagLib reads several
// back in another order, and writing them would be refused.
var oneGenre = []string{".wma"}

// OneGenre says whether the file of this name takes a single genre.
func OneGenre(file string) bool { return slices.Contains(oneGenre, strings.ToLower(path.Ext(file))) }

// genreRules are both by wrkit.TitleKey.
type genreRules struct {
	to   map[string][]string
	drop map[string]bool
}

// newGenreRules refuses empty names, a genre both mapped and left out, and
// chains: what a rule gives, no rule may change again.
func newGenreRules(set settings.Genres) (genreRules, error) {
	out := genreRules{to: map[string][]string{}, drop: map[string]bool{}}
	for _, name := range set.Drop {
		key := wrkit.TitleKey(name)
		if key == "" {
			return out, fmt.Errorf("genre rules: empty name in drop")
		}
		out.drop[key] = true
	}

	names := map[string]string{} // as written, for the messages
	for name, to := range set.Map {
		key := wrkit.TitleKey(name)
		switch {
		case key == "" || len(to) == 0 || slices.ContainsFunc(to, func(one string) bool { return wrkit.TitleKey(one) == "" }):
			return out, fmt.Errorf("genre rules: %q in map has an empty name; to leave a genre out, list it in drop", name)
		case out.drop[key]:
			return out, fmt.Errorf("genre rules: %q is in map and in drop", name)
		case out.to[key] != nil:
			return out, fmt.Errorf("genre rules: %q is in map twice", name)
		}
		out.to[key], names[key] = to, name
	}
	return out, out.chained(names)
}

// chained finds a target that is left out or becomes something else.
func (r genreRules) chained(names map[string]string) error {
	for key, targets := range r.to {
		for _, target := range targets {
			next := wrkit.TitleKey(target)
			if r.drop[next] {
				return fmt.Errorf("genre rules: %q becomes %q, which is in drop", names[key], target)
			}
			again := r.to[next]
			if next != key && again != nil && !slices.Equal(again, []string{target}) {
				return fmt.Errorf("genre rules: chain: %q becomes %q, which becomes %q; name the last one at once", names[key], target, strings.Join(again, ", "))
			}
		}
	}
	return nil
}

// apply maps and drops, then leaves out repeats; the order stays.
func (r genreRules) apply(genres []string) []string {
	if len(r.to) == 0 && len(r.drop) == 0 {
		return genres
	}
	var out []string
	seen := map[string]bool{}
	for _, genre := range genres {
		key := wrkit.TitleKey(genre)
		if r.drop[key] {
			continue
		}
		targets := r.to[key]
		if targets == nil {
			targets = []string{genre}
		}
		for _, target := range targets {
			if next := wrkit.TitleKey(target); !seen[next] {
				seen[next] = true
				out = append(out, target)
			}
		}
	}
	return out
}

// Genres is what the genre rules make of a list of genres.
func (r TagRules) Genres(genres []string) []string { return r.genres.apply(genres) }

// Regenre returns the genre tags of a file that the genre rules change, none
// of those the rules ignore. An empty one is removed; the single genre first
// takes the next of the list beside it.
func (r TagRules) Regenre(tags model.Tags, file string) model.Tags {
	out := model.Tags{}
	for _, name := range genreTags {
		if r.byName[name] == ruleIgnore {
			continue
		}
		now := wrkit.Values(tags, name)
		will := r.genres.apply(now)
		if name == model.TagGenre && len(will) == 0 && len(now) > 0 {
			rest := r.genres.apply(wrkit.Values(tags, genreList))
			will = rest[:min(len(rest), 1)]
		}
		if slices.Equal(now, will) {
			continue
		}
		if OneGenre(file) && len(will) > 1 {
			will = will[:1]
		}
		if !slices.Equal(now, will) {
			out[name] = will
		}
	}
	return out
}

// OfferGenres applies the genre rules to the tags a release proposes. A genre
// left out is no longer proposed; that clears nothing.
func (r TagRules) OfferGenres(proposed model.Tags, file string) {
	for name, values := range r.Regenre(proposed, file) {
		if len(values) == 0 {
			delete(proposed, name)
			continue
		}
		proposed[name] = values
	}
}

// MapGenres applies the genre rules to the wish of an import: to what the
// file would have, wherever its genres come from. keep wins for what the file
// has.
func (r TagRules) MapGenres(now, want model.Tags, file string) {
	for name, values := range r.Regenre(Merge(now, want), file) {
		if r.byName[name] == ruleKeep && wrkit.Get(now, name) != "" {
			continue
		}
		want[name] = values
	}
}

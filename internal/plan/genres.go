package plan

import (
	"fmt"
	"maps"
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

// genreSep stands between genres some programs write as one value.
const genreSep = ";"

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

// named says whether a rule is about a genre.
func (r genreRules) named(genre string) bool {
	key := wrkit.TitleKey(genre)
	return r.drop[key] || r.to[key] != nil
}

// split takes "Pop Rock; Live" for two genres where a rule names one of them.
func (r genreRules) split(genres []string) []string {
	var out []string
	for _, genre := range genres {
		parts := strings.Split(genre, genreSep)
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if r.named(genre) || !slices.ContainsFunc(parts, r.named) {
			parts = []string{genre}
		}
		out = append(out, parts...)
	}
	return out
}

// apply maps and drops; the order stays. What a rule gives is there once, but
// repeats no rule is about are left alone.
func (r genreRules) apply(genres []string) []string {
	all := r.split(genres)
	if !slices.ContainsFunc(all, r.named) {
		return genres
	}
	var out []string
	given, there := map[string]bool{}, map[string]bool{} // by a rule; at all
	for _, genre := range all {
		key := wrkit.TitleKey(genre)
		if r.drop[key] || genre == "" {
			continue
		}
		targets := r.to[key]
		if targets == nil {
			if !given[key] {
				there[key], out = true, append(out, genre)
			}
			continue
		}
		for _, target := range targets {
			next := wrkit.TitleKey(target)
			if !there[next] {
				out = append(out, target)
			}
			given[next], there[next] = true, true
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
			if len(r.genres.split(now)) > 1 {
				continue // one would be lost that no rule is about
			}
			will = will[:1]
		}
		if !slices.Equal(now, will) {
			out[name] = will
		}
	}
	return out
}

// OfferGenres is what a release proposes after the genre rules. A genre left
// out is no longer proposed; that clears nothing. It comes before Wish, which
// may take the list away.
func (r TagRules) OfferGenres(proposed model.Tags, file string) model.Tags {
	out := maps.Clone(proposed)
	for name, values := range r.Regenre(proposed, "") {
		if len(values) == 0 {
			delete(out, name)
			continue
		}
		if name == model.TagGenre && OneGenre(file) {
			values = values[:1]
		}
		out[name] = values
	}
	return out
}

// OwnGenres applies the genre rules on import to the genres a file keeps, as
// the wish names no others. keep leaves them.
func (r TagRules) OwnGenres(now, want model.Tags, file string) {
	for name, values := range r.Regenre(now, file) {
		wished := slices.ContainsFunc(slices.Collect(maps.Keys(want)), func(tag string) bool { return SameTag(tag, name) })
		if !wished && r.byName[name] != ruleKeep {
			want[name] = values
		}
	}
}

// KeepsGenre says whether one of the protected fields is a genre: then the
// rules leave all genres of the album.
func KeepsGenre(kept []string) bool {
	return slices.ContainsFunc(kept, func(tag string) bool {
		return slices.ContainsFunc(genreTags, func(genre string) bool { return SameKept(tag, genre) })
	})
}

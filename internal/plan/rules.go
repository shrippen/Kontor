package plan

import (
	"fmt"
	"maps"

	"kontor/internal/model"
	"kontor/internal/settings"
	"kontor/internal/wrkit"
)

// TagRules say how a proposal meets the tags a file has already.
type TagRules struct {
	byName map[string]tagRule
	genres genreRules
}

type tagRule int

const (
	ruleKeep   tagRule = iota + 1 // only fill it where the file has none
	ruleIgnore                    // never touch it
	ruleRemove                    // always clear it
)

// NewTagRules checks the lists of the settings.
func NewTagRules(set settings.Tags) (TagRules, error) {
	out := TagRules{byName: map[string]tagRule{}}
	for _, list := range []struct {
		rule  tagRule
		names []string
	}{{ruleKeep, set.Keep}, {ruleIgnore, set.Ignore}, {ruleRemove, set.Remove}} {
		for _, name := range list.names {
			name = wrkit.NormKey(name)
			if _, twice := out.byName[name]; twice || name == "" {
				return TagRules{}, fmt.Errorf("tag rules: %q is empty or there twice", name)
			}
			out.byName[name] = list.rule
		}
	}
	genres, err := newGenreRules(set.Genres)
	out.genres = genres
	return out, err
}

// Wish turns a proposal into what the file should become.
func (r TagRules) Wish(now, proposal model.Tags) model.Tags {
	out := maps.Clone(proposal)
	if out == nil {
		out = model.Tags{}
	}
	for name, rule := range r.byName {
		switch rule {
		case ruleIgnore:
			delete(out, name)
		case ruleKeep:
			if wrkit.Get(now, name) != "" {
				delete(out, name)
			}
		case ruleRemove:
			out[name] = nil
		}
	}
	return out
}

// Only is Wish for tags beside the proposal: the rules say what becomes of
// these, and of no other tag.
func (r TagRules) Only(now, tags model.Tags) model.Tags {
	out := r.Wish(now, tags)
	maps.DeleteFunc(out, func(name string, _ []string) bool {
		_, ours := tags[name]
		return !ours
	})
	return out
}

// tagComment is the one tag tidying empties (E-18).
const tagComment = "COMMENT"

// Tidy empties the comment, unless the rules keep it or leave it alone:
// they win over tidying.
func (r TagRules) Tidy(want model.Tags) model.Tags {
	if rule := r.byName[tagComment]; rule == ruleKeep || rule == ruleIgnore {
		return want
	}
	out := maps.Clone(want)
	if out == nil {
		out = model.Tags{}
	}
	out[tagComment] = nil
	return out
}

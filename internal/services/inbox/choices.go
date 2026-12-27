package inbox

import (
	"slices"
	"strings"

	"kontor/internal/match"
	"kontor/internal/model"
)

// Choice is a release the owner may store a folder as.
type Choice struct {
	model.Candidate
	Percent int // its match, cut to whole percent
	// Apart is what sets it apart from a choice that would read the same,
	// e.g. "DE · CAT 1".
	Apart string
}

// shownAs is what the list shows of every choice.
type shownAs struct {
	title, artist, format    string
	year, percent, missing   int
	unscored, heard, guessed bool
}

func (c Choice) shownAs() shownAs {
	return shownAs{c.Title, c.Artist, c.Format, c.Year, c.Percent, c.Missing, c.Unscored != "", c.ByFingerprint, c.Wide}
}

// choose fills the releases to choose from.
func choose(r *Result) {
	for _, c := range r.Candidates {
		r.Choices = append(r.Choices, Choice{Candidate: c, Percent: match.Percent(c.Match)})
	}
	for i, c := range r.Choices {
		r.Choices[i].Apart = apart(c, r.Choices)
	}
}

// apart tells of country, label and catalogue number those in which the
// choices that read like c differ.
func apart(c Choice, all []Choice) string {
	var out []string
	for _, fact := range []func(Choice) string{
		func(c Choice) string { return c.Country },
		func(c Choice) string { return c.Label },
		func(c Choice) string { return c.CatalogNumber },
	} {
		differs := func(o Choice) bool { return o.shownAs() == c.shownAs() && fact(o) != fact(c) }
		if fact(c) != "" && slices.ContainsFunc(all, differs) {
			out = append(out, fact(c))
		}
	}
	return strings.Join(out, " · ")
}

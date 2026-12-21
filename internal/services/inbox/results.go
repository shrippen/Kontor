package inbox

import (
	"slices"
	"strings"

	"kontor/internal/match"
	"kontor/internal/model"
)

// Result is an inbox folder with what its last search found.
type Result struct {
	model.Found
	Percent int               // the best release's match, cut to whole percent: 94.6 is 94
	Sure    bool              // match.Sure with the setting: high enough to import without asking
	Import  model.ChangeState // its import, once one was carried out or began; "" before
	Askable bool              // the owner may store it now (Ask): Watch writes, no import, no problem, something to store
	Choices []Choice          // the releases to choose from, best first, when Askable
	Bootleg bool              // from bootleg: never searched, keeps its own tags (E-03)
}

// Choice is a release the owner may store a folder as.
type Choice struct {
	model.Candidate
	Percent int // its match, cut to whole percent
}

// Results lists what the background search found for the folders in auto
// and preview, and the folders in bootleg, by folder. Nothing is searched
// here; a folder not yet quiet is missing.
func (s *Service) Results() ([]Result, error) {
	found, err := s.matches.All()
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(found))
	for _, f := range found {
		r := Result{Found: f, Bootleg: isBootleg(f.Folder)}
		if len(f.Candidates) > 0 && f.Candidates[0].Unscored == "" {
			r.Percent = match.Percent(f.Candidates[0].Match)
			r.Sure = match.Sure(f.Candidates[0].Match, s.rules.Sure)
		}
		if _, r.Import, err = s.changes.Tried(f.Folder); err != nil {
			return nil, err
		}
		r.Askable = s.Writes() && r.Import == "" && f.Problem == "" && (r.Bootleg || len(f.Candidates) > 0)
		if r.Askable {
			for _, c := range f.Candidates {
				r.Choices = append(r.Choices, Choice{Candidate: c, Percent: match.Percent(c.Match)})
			}
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Result) int { return strings.Compare(a.Folder, b.Folder) })
	return out, nil
}

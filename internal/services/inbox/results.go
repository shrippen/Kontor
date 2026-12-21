package inbox

import (
	"math"
	"slices"
	"strings"

	"kontor/internal/model"
)

// sureMatch is the match from which an album counts as sure (E-05: the
// default; the setting comes with the import).
const sureMatch = 95

// Result is an inbox folder with what its last search found.
type Result struct {
	model.Found
	Percent int  // the best release's match, cut to whole percent: 94.6 is 94
	Sure    bool // Percent is at least sureMatch
}

// Results lists what the background search found for the folders in auto
// and preview, by folder. Nothing is searched here; a folder not searched
// yet is missing.
func (s *Service) Results() ([]Result, error) {
	found, err := s.matches.All()
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(found))
	for _, f := range found {
		r := Result{Found: f}
		if len(f.Candidates) > 0 && f.Candidates[0].Unscored == "" {
			r.Percent = Percent(f.Candidates[0].Match)
			r.Sure = r.Percent >= sureMatch
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b Result) int { return strings.Compare(a.Folder, b.Folder) })
	return out, nil
}

// Percent is how a match shows on the page and the command line: cut to
// whole percent, so 94.6 reads 94 and only a sure match reads 95.
func Percent(match float64) int { return int(math.Floor(match)) }

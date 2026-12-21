package inbox

import (
	"slices"
	"strings"

	"kontor/internal/model"
)

// sureMatch is the match from which an album counts as sure (E-05: the
// default; the setting comes with the import).
const sureMatch = 95.0

// Waiting is an inbox folder with what its last search found.
type Waiting struct {
	model.Found
	Sure bool // the best release matches at least sureMatch
}

// Waiting lists what the background search found for each folder in auto
// and preview, by folder. Nothing is searched here.
func (s *Service) Waiting() ([]Waiting, error) {
	found, err := s.matches.All()
	if err != nil {
		return nil, err
	}
	out := make([]Waiting, 0, len(found))
	for _, f := range found {
		w := Waiting{Found: f}
		if len(f.Candidates) > 0 {
			best := f.Candidates[0]
			w.Sure = best.Unscored == "" && best.Match >= sureMatch
		}
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b Waiting) int { return strings.Compare(a.Folder, b.Folder) })
	return out, nil
}

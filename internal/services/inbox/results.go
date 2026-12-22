package inbox

import (
	"slices"
	"strings"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/services/change"
)

// Result is an inbox folder with what its last search found.
type Result struct {
	model.Found
	Percent   int               // the best release's match, cut to whole percent: 94.6 is 94
	Sure      bool              // match.Sure with the setting: high enough to import without asking
	Import    model.ChangeState // its import, once one was carried out or began; "" before
	Askable   bool              // the owner may ask for a preview now (AskPreview): Watch writes, no import, no problem
	Choices   []Choice          // the releases to choose from, best first, when Askable
	PlanID    int64             // the newest preview of its import, when Askable, else 0 (AskStore)
	Plan      []change.StepView // what that preview does, file by file
	Originals int               // the files that preview takes from the inbox to the trash
	Album     string            // which album the preview is for
	Replaces  string            // the library folder the preview puts in the trash (E-10), or ""
	Joins     string            // the library folder the preview adds lacking tracks to (E-10), or ""
	Warning   string            // what the preview warns of: damaged files (E-13), or ""
	Computing bool              // a preview of it waits or runs
	Divisible bool              // the owner may ask to split it now (AskSplit)
	Stale     bool              // the folder changed after the preview: a new one is needed
	Bootleg   bool              // from bootleg: never searched, keeps its own tags (E-03)
	There     *There            // the album of the library it is in already, with both sounds (E-10); nil if none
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
	folders := make([]string, 0, len(found))
	for folder := range found {
		folders = append(folders, folder)
	}
	tried, err := s.changes.TriedStates(folders)
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(found))
	rows := make([]asked, 0, len(found))
	for _, f := range found {
		r := Result{Found: f, Bootleg: isBootleg(f.Folder)}
		if len(f.Candidates) > 0 && f.Candidates[0].Unscored == "" {
			r.Percent = match.Percent(f.Candidates[0].Match)
			r.Sure = isSure(f, s.rules.Sure)
		}
		r.Import = tried[f.Folder]
		r.Askable = s.Writes() && r.Import == ""
		r.Divisible = s.Writes() && divisible(f) && !standing(r.Import) && !s.computing(f.Folder)
		var planned model.Change
		if r.Askable {
			if planned, err = s.offer(&r); err != nil {
				return nil, err
			}
		}
		out = append(out, r)
		rows = append(rows, asked{r, planned})
	}

	// One read for all rows: a query per row is too slow for a full inbox.
	cat, err := s.read(rows)
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		out[i].There = thereIn(row.r, row.planned, cat)
	}
	slices.SortFunc(out, func(a, b Result) int { return strings.Compare(a.Folder, b.Folder) })
	return out, nil
}

// offer fills what an askable folder shows: the releases to choose from
// and the newest preview of its import, which it returns.
func (s *Service) offer(r *Result) (model.Change, error) {
	for _, c := range r.Candidates {
		r.Choices = append(r.Choices, Choice{Candidate: c, Percent: match.Percent(c.Match)})
	}
	planned, err := s.changes.Planned(r.Folder)
	r.PlanID = planned.ID
	r.Plan, r.Originals = change.Originals(change.View(planned))
	r.Stale = planned.ID != 0 && stale(r.Found, planned)
	r.Album = change.Album(planned)
	r.Replaces = planned.Replaces
	if len(planned.Joins) > 0 {
		r.Joins = planned.Folder
	}
	r.Warning = planned.Note
	r.Computing = s.computing(r.Folder)
	return planned, err
}

// Seen is the preview the row shows for storing together with others:
// none while it is computing or stale (0).
func (r Result) Seen() int64 {
	if r.Computing || r.Stale {
		return 0
	}
	return r.PlanID
}

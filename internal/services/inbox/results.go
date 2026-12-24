package inbox

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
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
	Computing bool              // a preview of it waits or runs
	Queued    bool              // its import, move, trash or split waits or runs
	Auto      bool              // it is in auto and sure: Kontor imports it by itself
	Divisible bool              // the owner may ask to split it now (AskSplit)
	Stale     bool              // the folder changed after the preview: a new one is needed
	Source    Come              // the page it comes from (W-02); empty: not known
	Searching bool              // the owner asked for a new search that waits or runs
	Next      time.Time         // when it is searched again by itself (W-01); zero: never
	Bootleg   bool              // from bootleg: never searched, keeps its own tags (E-03)
	There     *There            // the album of the library it is in already, with both sounds (E-10); nil if none
}

// Hit says whether an album that waited in prepare has a sure release now
// and the owner's preview is what comes next (W-03); none can while
// nothing may be written.
func (r Result) Hit() bool {
	previewed := r.Computing || (r.PlanID != 0 && !r.Stale)
	return waits(r.Folder) && r.Sure && r.Askable && r.Import == "" && r.Problem == "" && !previewed
}

// Choice is a release the owner may store a folder as.
type Choice struct {
	model.Candidate
	Percent int // its match, cut to whole percent
}

// Results lists what the background search found for the folders in auto
// and preview, and the folders in bootleg, by folder. Nothing is searched
// here; a folder not yet quiet is missing, unless it was just moved.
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
	sources, err := s.matches.Sources()
	if err != nil {
		return nil, err
	}
	auto, err := s.imports()
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(found))
	rows := make([]asked, 0, len(found))
	for _, f := range found {
		r := s.resultOf(f, tried[f.Folder], auto)
		var planned model.Change
		if r.Askable {
			if planned, err = s.offer(&r); err != nil {
				return nil, err
			}
		}
		s.stand(&r, previewOf(planned))
		r.Source = comeFrom(sources, f.Folder)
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

// imports says whether a pass imports what is sure in auto: not while folders of the
// library cannot be read (see importSure).
func (s *Service) imports() (bool, error) {
	shut, err := s.albums.Shut()
	return len(shut.Told()) == 0, err
}

// resultOf is what the row of one folder whose import is in this state says by
// itself; stand adds what hangs on its preview. auto is imports.
func (s *Service) resultOf(f model.Found, state model.ChangeState, auto bool) Result {
	r := Result{Found: f, Bootleg: isBootleg(f.Folder), Import: state}
	if len(f.Candidates) > 0 && f.Candidates[0].Unscored == "" {
		r.Percent = match.Percent(f.Candidates[0].Match)
		r.Sure = isSure(f, s.rules.Sure)
	}
	open := r.Shut() == "" && !s.Shut().Set().Holds(f.Folder)
	r.Askable = s.Writes() && open && askable(r.Import)
	r.Divisible = s.Writes() && open && divisible(f) && !standing(r.Import) && !s.computing(f.Folder)
	r.Searching = s.queue.Busy(askSearch, f.Folder)
	r.Queued = slices.ContainsFunc([]jobs.Kind{askStore, askMove, askTrash, askSplit}, func(kind jobs.Kind) bool { return s.queue.Busy(kind, f.Folder) })
	r.Auto = auto && r.Askable && r.Import == "" && takes(f, s.rules.Sure)
	return r
}

// stand fills what hangs on the newest preview of the folder's import, the zero
// preview for none.
func (s *Service) stand(r *Result, planned model.Preview) {
	if !r.Askable {
		return
	}
	r.PlanID = planned.ID
	r.Stale = planned.ID != 0 && outdated(r.Found, planned)
	r.Computing = s.computing(r.Folder)
	r.Auto = r.Auto && planned.ID == 0 // a preview of the owner holds the folder
	if planned.ID == 0 || r.Stale {
		r.Next = s.next(r.Found)
	}
}

// offer fills what an askable folder shows: the releases to choose from
// and the newest preview of its import, which it returns.
func (s *Service) offer(r *Result) (model.Change, error) {
	for _, c := range r.Candidates {
		r.Choices = append(r.Choices, Choice{Candidate: c, Percent: match.Percent(c.Match)})
	}
	planned, err := s.changes.Planned(r.Folder)
	r.Plan, r.Originals = change.Originals(change.View(planned))
	r.Album = change.Album(planned)
	r.Replaces = planned.Replaces
	if len(planned.Joins) > 0 {
		r.Joins = planned.Folder
	}
	return planned, err
}

// Stage says whose turn the folder is; the inbox page and the start page go by it.
func (r Result) Stage() model.Stage {
	switch {
	case r.Computing || r.Searching || r.Queued || r.Import == model.StateRunning || r.Import == model.StateReverting:
		return model.StageWorking
	case r.Askable && r.Seen() != 0:
		return model.StageReady
	case r.Auto || r.Tries == unsearched && r.Problem == "" || !r.Next.IsZero():
		return model.StageWorking
	}
	return model.StageYours
}

// Unsure names what Waiting hangs on that is not in the database.
func (s *Service) Unsure() string { return fmt.Sprint(s.queue.Changes(), s.Shut()) }

// Seen is the preview the row shows for storing together with others:
// none while it is computing or stale (0).
func (r Result) Seen() int64 {
	if r.Computing || r.Stale {
		return 0
	}
	return r.PlanID
}

// Waiting is how many folders wait, by whose turn each is: all that were found,
// but those a finished import emptied. The previews are read at once: one look
// per folder is too slow for a full inbox.
func (s *Service) Waiting() (model.Count, error) {
	found, err := s.matches.All()
	if err != nil {
		return model.Count{}, err
	}
	tried, previews, err := s.changes.Previews(slices.Collect(maps.Keys(found)))
	if err != nil {
		return model.Count{}, err
	}
	auto, err := s.imports()
	if err != nil {
		return model.Count{}, err
	}
	var out model.Count
	for folder, f := range found {
		if tried[folder] == model.StateApplied {
			continue
		}
		r := s.resultOf(f, tried[folder], auto)
		s.stand(&r, previews[folder])
		out.Waits(r.Stage())
	}
	return out, nil
}

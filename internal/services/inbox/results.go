package inbox

import (
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"kontor/internal/match"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/prepare"
	"kontor/internal/wrkit"
)

// Result is an inbox folder with what its last search found.
type Result struct {
	model.Found
	Percent   int               // the best release's match, cut to whole percent: 94.6 is 94
	Sure      bool              // match.Sure with the setting: high enough to import without asking
	Tied      bool              // only a tie between editions keeps the best one from being Sure
	Import    model.ChangeState // its import, once one was carried out or began; "" before
	Askable   bool              // the owner may ask for a preview now (AskPreview): Watch writes, no import, no problem
	Choices   []Choice          // the releases to choose from, best first, when Askable
	PlanID    int64             // the newest preview of its import, when Askable, else 0 (AskStore)
	Plan      []change.StepView // what that preview does, file by file
	Originals int               // the files that preview takes from the inbox to the trash
	// Archive is what the Cover Art Archive said for that preview, "" if it
	// was not asked; ArchiveSum names the picture it gave.
	Archive     model.ArchiveAnswer
	ArchiveSum  string
	NoGenres    string          // why the preview has no genres as asking failed, or ""
	Album       string          // which album the preview is for
	PlanRelease string          // the release of the preview, "" for none or from own tags
	Replaces    string          // the library folder the preview puts in the trash (E-10), or ""
	Joins       string          // the library folder the preview adds lacking tracks to (E-10), or ""
	Doubts      []model.Doubt   // why that replacement is not proven better and whole (Z-12)
	Computing   bool            // a preview of it waits or runs
	Queued      bool            // its import, move, trash or split waits or runs
	Storing     bool            // of those, its import: queued, ordered or in a pass
	Auto        bool            // it is in auto and sure: Kontor imports it by itself
	Divisible   bool            // the owner may ask to split it now (AskSplit)
	Stale       bool            // the folder changed after the preview: a new one is needed
	Dropped     bool            // a request from before a restart was not done: the folder changed
	Source      Come            // the page it comes from (W-02); empty: not known
	Searching   bool            // the owner asked for a new search that waits or runs
	Next        time.Time       // when it is searched again by itself (W-01); zero: never
	Failed      bool            // the last search failed; it is tried again
	GivenUp     bool            // what the owner asked for was given up after restarts
	Retry       *Retry          // the next try of a preview MusicBrainz was too busy for; nil: none
	Reimport    *Reimport       // the next try of an import of auto that failed; nil: none
	Importing   bool            // a pass imports it just now
	Blocked     Block           // why it is not imported by itself, though it is in auto and sure
	onward      bool            // without a job, Kontor gets on with it by itself
	Bootleg     bool            // from bootleg: never searched, keeps its own tags (E-03)
	There       *There          // the album of the library it is in already, with both sounds (E-10); nil if none
	release     model.Candidate // the release it stands for, see chosen
	tagged      model.Candidate // the names in the tags of a bootleg
	Cover       string          // the colour of its cover, "" none; see Service.Cover
	CoverSum    string          // names that picture: another one, another sum
	Paired      bool            // the owner assigned its files to tracks by hand (E-08)
	Unpaired    bool            // he did, but the folder changed since: it holds no longer
	void        int64           // previews up to this one are not to be stored (E-08)
	assigned    model.Candidate // the release the owner assigned its files to
	short       bool            // the preview lacks tracks of that release (E-09)
	shut        bool            // folders of the library cannot be read, see importSure
}

// Hit says whether an album that waited in prepare has a release now, sure or
// one of equal editions, and the owner's preview is what comes next (W-03); none can while
// nothing may be written.
func (r Result) Hit() bool {
	previewed := r.Computing || (r.PlanID != 0 && !r.Stale)
	return waits(r.Folder) && (r.Sure || r.Tied) && r.Askable && r.Import == "" && r.Problem == "" && !previewed
}

// Left says what took a folder out of the inbox since the change numbered from,
// and where it was stored.
func (s *Service) Left(folder string, from int64) (model.Left, string, error) {
	return s.changes.Left(folder, from)
}

// Anew says whether r is another album than the one that lay in its folder
// when the change numbered from was the newest.
func (s *Service) Anew(r Result, from int64) (bool, error) {
	return s.changes.Anew(r.Folder, from, r.Searched)
}

// Resting says whether nothing is taken in by itself, as a copy of the database
// was put back; EndRest ends that, for the audiobooks too.
func (s *Service) Resting() (bool, error) { return s.changes.Resting() }

func (s *Service) EndRest() error { return s.changes.EndRest() }

// Results lists what the background search found for the folders in auto
// and preview, and the folders in bootleg, by folder. Nothing is searched
// here; a folder not yet quiet is missing, unless it was just moved.
func (s *Service) Results() ([]Result, error) {
	found, err := s.matches.All()
	if err != nil {
		return nil, err
	}
	return s.resultsOf(found)
}

// resultsOf is Results of these searches.
func (s *Service) resultsOf(found map[string]model.Found) ([]Result, error) {
	folders := make([]string, 0, len(found))
	for folder := range found {
		folders = append(folders, folder)
	}
	before := s.atWorkIn(folders)
	// Which folders have a preview, at once: a query per folder to learn that
	// most have none is slow for a full inbox.
	tried, previews, err := s.changes.Previews(folders)
	if err != nil {
		return nil, err
	}
	sources, err := s.matches.Sources()
	if err != nil {
		return nil, err
	}
	block, err := s.block()
	if err != nil {
		return nil, err
	}
	covers, err := s.matches.Covers()
	if err != nil {
		return nil, err
	}
	pairs, err := s.matches.Pairings()
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(found))
	rows := make([]asked, 0, len(found))
	for _, f := range found {
		r := s.resultOf(f, tried[f.Folder], block, before[f.Folder])
		held(&r, pairs)
		s.recall(&r)
		r.GivenUp = s.gaveUp(f.Folder)
		_, r.Dropped = s.dropped.Load(f.Folder)
		covered(&r, covers[f.Folder])
		var planned model.Change
		if r.Askable {
			if planned, err = s.offerListed(&r, previews[f.Folder]); err != nil {
				return nil, err
			}
		}
		s.stand(&r, previewOf(planned))
		if err := s.sayMiss(&r); err != nil {
			return nil, err
		}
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
		out[i].release = chosen(row.r, row.planned)
		out[i].short = out[i].Seen() != 0 && len(row.planned.Joins) == 0 && short(row.planned, checkOf(row.r.Candidates, out[i].release))
	}
	slices.SortFunc(out, func(a, b Result) int { return strings.Compare(a.Folder, b.Folder) })
	return out, nil
}

// covered gives a row the cover kept for the files it holds.
func covered(r *Result, kept repos.KeptCover) {
	if same(kept.Unit, r.Found) {
		r.Cover, r.CoverSum = kept.Color, kept.Sum
	}
}

// resultOf is what the row of one folder whose import is in this state says by
// itself; stand adds what hangs on its preview. block is block, before is work as
// it was before the state was read.
func (s *Service) resultOf(f model.Found, state model.ChangeState, block Block, before atWork) Result {
	r := Result{Found: f, Bootleg: prepare.IsBootleg(f.Folder), Import: state, shut: block == BlockShut}
	if len(f.Candidates) > 0 && f.Candidates[0].Unscored == "" {
		r.Percent = match.Percent(f.Candidates[0].Match)
		r.Sure = isSure(f, s.rules.Sure)
		r.Tied = f.Candidates[0].Tied && isHit(f, s.rules.Sure)
	}
	open := r.Shut() == "" && !s.barred(f.Folder)
	r.Askable = s.Writes() && open && askable(r.Import)
	r.Divisible = s.Writes() && open && divisible(f) && !standing(r.Import) && !s.computing(f.Folder)
	now := before.or(s.work(f.Folder))
	r.Searching, r.Queued, r.Storing, r.Importing = now.searching, now.queued, now.storing, now.importing
	r.Computing = r.Askable && now.computing
	if r.Askable && r.Import == "" && takes(f, s.rules.Sure) {
		r.Auto, r.Blocked = block == "", block
	}
	return r
}

// stand fills what hangs on the newest preview of the folder's import, the zero
// preview for none, and then whether Kontor gets on with the folder.
func (s *Service) stand(r *Result, planned model.Preview) {
	if r.Askable {
		s.hang(r, planned)
	}
	if r.Askable && !r.Computing {
		r.Retry = s.retryOf(r.Found)
	}
	if r.Auto && !r.Computing && !r.Queued && !r.Importing {
		r.Reimport = s.reimportOf(r.Found)
	}
	r.onward = s.onward(*r)
}

// hang is what hangs on the preview of an askable folder.
func (s *Service) hang(r *Result, planned model.Preview) {
	r.PlanID = planned.ID
	r.Stale = planned.ID != 0 && (planned.ID <= r.void || s.isStale(r.Found, planned))
	r.Computing = r.Computing || s.computing(r.Folder)
	if planned.ID != 0 { // a preview of the owner holds the folder
		r.Auto, r.Blocked = false, ""
	}
	if planned.ID == 0 || r.Stale {
		r.Next = s.next(r.Found)
	}
	if r.Seen() != 0 {
		r.Blocked = s.holdup()
	}
}

// offer fills what an askable folder shows: the releases to choose from
// and the newest preview of its import, which it returns.
func (s *Service) offer(r *Result) (model.Change, error) {
	choose(r)
	return s.planOf(r)
}

// offerListed is offer for a row of the list: the preview is read only where
// listed, what Previews told of the folder, has one.
func (s *Service) offerListed(r *Result, listed model.Preview) (model.Change, error) {
	choose(r)
	if listed.ID == 0 {
		return model.Change{}, nil
	}
	return s.planOf(r)
}

// planOf fills what the newest preview of the folder's import shows and
// returns it.
func (s *Service) planOf(r *Result) (model.Change, error) {
	planned, err := s.changes.Planned(r.Folder)
	r.Plan, r.Originals = change.Originals(change.View(planned))
	r.Album = change.Album(planned)
	// As the steps write it, where they do; the report knows better.
	r.PlanRelease = wrkit.Get(change.Wanted(planned), model.TagReleaseID)
	r.Replaces, r.Doubts = planned.Replaces, planned.Doubts
	if len(planned.Joins) > 0 {
		r.Joins = planned.Folder
	}
	if err == nil && planned.ID != 0 {
		s.reportSaid(r, planned)
	}
	return planned, err
}

// reportSaid fills what the report of a preview tells: the release it took,
// which its steps name only where a tag changes, and the archive. A report
// that cannot be read only leaves these out.
func (s *Service) reportSaid(r *Result, planned model.Change) {
	report, err := s.changes.Report(planned.ID)
	if err != nil {
		slog.Warn("report of a preview", "change", planned.ID, "err", err)
		return
	}
	if report == nil {
		return
	}
	if report.Chosen != nil {
		r.PlanRelease = report.Chosen.ID
	}
	r.Archive, r.NoGenres = report.Archive, report.NoGenres
	for _, step := range planned.Steps {
		if step.Kind == model.StepWrite && model.IsCover(step.To.Rel) {
			r.ArchiveSum = step.FromSum
		}
	}
}

// isStale says whether a preview of the folder holds no longer, as its row has
// it: outdated, or written past, as an order for all found.
func (s *Service) isStale(f model.Found, planned model.Preview) bool {
	return outdated(f, planned) || s.orders.written(f.Folder, planned.ID)
}

// Seen is the preview the row shows for storing together with others:
// none while it is computing or stale (0).
func (r Result) Seen() int64 {
	if r.Computing || r.Stale {
		return 0
	}
	return r.PlanID
}

// Failing is how many folders there are whose import failed, so their files are back. It
// counts until the album got in, but not while a job or a pass is at it.
func (s *Service) Failing() (n int, err error) {
	folders, err := s.matches.Folders()
	if err != nil {
		return 0, err
	}
	before := s.atWorkIn(folders)
	states, err := s.changes.TriedStates(folders)
	if err != nil {
		return 0, err
	}
	for folder, state := range states {
		if state == model.StateFailed && before[folder].or(s.work(folder)) == (atWork{}) {
			n++
		}
	}
	return n, nil
}

// Waiting is how many folders wait, by whose turn each is: all that were found,
// but those a finished import emptied. The previews are read at once: one look
// per folder is too slow for a full inbox.
func (s *Service) Waiting() (model.Count, error) {
	found, err := s.matches.All()
	if err != nil {
		return model.Count{}, err
	}
	folders := slices.Collect(maps.Keys(found))
	before := s.atWorkIn(folders)
	tried, previews, err := s.changes.Previews(folders)
	if err != nil {
		return model.Count{}, err
	}
	block, err := s.block()
	if err != nil {
		return model.Count{}, err
	}
	pairs, err := s.matches.Pairings()
	if err != nil {
		return model.Count{}, err
	}
	var out model.Count
	for folder, f := range found {
		if tried[folder] == model.StateApplied {
			continue
		}
		r := s.resultOf(f, tried[folder], block, before[folder])
		held(&r, pairs)
		s.stand(&r, previews[folder])
		out.Waits(r.Stage())
	}
	return out, nil
}

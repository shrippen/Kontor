package history

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// The trash as the history tells it. No page may wait for the disk, so a job
// looks what is still there and the page shows what it saw:
//
//	page ─► changes (database) + last count (memory) ─► rows
//	  └──► askCount ─► per library: walk its trash ─► per change: files, bytes
//	                                                  the rest: loose
//
// The page reads the steps only of changes the count does not know, so a long
// history that was emptied costs little.
//
// Putting files back is an undo.

// askCount is the job that looks into the trashes.
const askCount jobs.Kind = "history.trash"

// TrashReason is why a change put files in the trash; the texts of the pages
// are trash.why.<reason> and trash.back.<reason>.
type TrashReason string

const (
	TrashReplaced TrashReason = "replaced" // an import took the place of an album
	TrashImported TrashReason = "imported" // the originals of an import
	TrashEdited   TrashReason = "edited"
	TrashText     TrashReason = "text"
	TrashDeleted  TrashReason = "deleted" // from the inbox
	TrashPicture  TrashReason = "picture"
	TrashRemoved  TrashReason = "removed" // an album that is there twice
	TrashRetired  TrashReason = "retired" // an original of an audiobook
	TrashUndone   TrashReason = "undone"
	TrashOther    TrashReason = "other" // none of the above
)

// TrashReasons are all of them, as the filter lists them.
var TrashReasons = []TrashReason{TrashReplaced, TrashImported, TrashEdited, TrashText, TrashDeleted, TrashPicture, TrashRemoved, TrashRetired, TrashUndone, TrashOther}

func reasonOf(t model.Trashed) TrashReason {
	switch {
	case t.Kind == model.ChangeUndo:
		return TrashUndone
	case t.Retired:
		return TrashRetired
	case t.Kind == model.ChangeImport && t.Replaced:
		return TrashReplaced
	case t.Kind == model.ChangeImport:
		return TrashImported
	case t.Kind == model.ChangeEdit:
		return TrashEdited
	case t.Kind == model.ChangeText:
		return TrashText
	case t.Kind == model.ChangeShelve:
		return TrashDeleted
	case t.Kind == model.ChangePicture:
		return TrashPicture
	case t.Kind == model.ChangeRemove:
		return TrashRemoved
	}
	return TrashOther
}

// Held is a number of files and their bytes.
type Held struct {
	Files int
	Bytes int64
}

func (h *Held) add(bytes int64) {
	h.Files++
	h.Bytes += bytes
}

// Counted says what is known of the files of a row.
type Counted string

const (
	CountDone    Counted = "done"
	CountWaiting Counted = "waiting" // the job has not looked yet
	CountFailed  Counted = "failed"  // the trash, or a folder of it, could not be read
	CountOpen    Counted = "open"    // a job is at the change: counted once it is over
)

// TrashRow is one change whose files lie in the trash.
type TrashRow struct {
	Line
	Reason  TrashReason
	Counted Counted
	Held    Held // of CountDone
	Put     int  // files the change put in the trash, of CountDone

	// Undoing is the undo of the change that is not over, its ID 0 if none:
	// until then the change needs what it put there.
	Undoing model.Change
}

// Open says whether the change, or its undo, is not over: its files must stay.
func (r TrashRow) Open() bool { return r.State.Open() || r.Undoing.ID != 0 }

// Partial says whether files of an applied change are gone, so that it cannot
// be taken back.
func (r TrashRow) Partial() bool {
	return r.Counted == CountDone && !r.Open() && r.Held.Files < r.Put
}

// TrashBin is the trash of one library.
type TrashBin struct {
	Library string
	Dir     string
	At      time.Time // of the last look, zero before the first
	Loose   Held      // files that have no row
	Empty   bool      // nothing at all, though something was: emptied, or not mounted
	Gone    bool      // nothing of what was there, though something else is
	Missing bool      // the folder is gone, though files should be there
	Shut    []string  // folders there is no right to read
	Wrong   string    // why it could not be read, or ""
}

// TrashFilter picks rows; nil and "" pick all.
type TrashFilter struct {
	Library *string // of the music if ""
	Reason  TrashReason
}

// TrashList is what the page of the trash shows.
type TrashList struct {
	Rows      []TrashRow // of the page asked for
	Page      int        // the one shown: at most the last
	More      bool       // older rows follow
	Bins      []TrashBin // those the filter picks, the music first
	Libraries []string   // all, the music first
	Reasons   map[TrashReason]int
	Total     int    // rows of the library picked, whatever the reason
	Emptied   bool   // a bin is Empty or Gone
	Counting  bool   // a number of the page is still to come
	Failed    string // why the last look failed, or ""
	ReadOnly  bool   // nothing can be put back now
}

// counted is what the last looks into the trashes saw, by library.
type counted struct {
	mu   sync.Mutex
	bins map[string]seenBin
	disk func(*change.Service) uint64 // change.Service.TrashDisk, faked by tests
}

// seenBin is one look. It is replaced by the next, never altered.
type seenBin struct {
	TrashBin // without Library and Dir
	of       map[int64]seenChange

	// had is what the disk is known by: the files last seen, each with its
	// change, 0 if loose, and disk the device they were on, 0 if no look saw
	// one. Both stay while the drive seems to be missing.
	had  map[string]int64
	disk uint64
}

// seenChange is what a look found of a change that was at rest.
type seenChange struct {
	held    Held
	put     int
	retired bool
	shut    bool // files of it may lie in a folder that could not be read
}

// emptied says whether nothing of the change is left.
func (c seenChange) emptied() bool { return c.held.Files == 0 && !c.shut }

// UseCounts has the trashes counted in queue, which changes nothing and so may
// be served while read-only.
func (s *Service) UseCounts(queue *jobs.Queue) {
	s.counts, s.seen.disk = queue, (*change.Service).TrashDisk
}

// Trash lists a page of what lies in the trashes, newest first, from page 1
// on, and has them looked at again. It reads only the database and the last
// look.
func (s *Service) Trash(filter TrashFilter, page int) (TrashList, error) {
	out := TrashList{Libraries: slices.Sorted(maps.Keys(s.libraries)), Reasons: map[TrashReason]int{}, ReadOnly: !s.queue.Serving()}
	// Read first: asking again forgets it.
	if s.counts != nil {
		if err := s.counts.Err(askCount, ""); err != nil {
			out.Failed = err.Error()
		}
	}
	if err := s.askCounts(); err != nil {
		return out, err
	}

	picked, err := s.pick(&out, filter)
	if err != nil {
		return out, err
	}
	out.Page = min(page, max(1, (len(picked)+pageSize-1)/pageSize))
	from := (out.Page - 1) * pageSize
	to := min(from+pageSize, len(picked))
	out.More = to < len(picked)
	return out, s.fill(&out, picked[from:to])
}

// looked returns the last looks.
func (s *Service) looked() map[string]seenBin {
	s.seen.mu.Lock()
	defer s.seen.mu.Unlock()
	return maps.Clone(s.seen.bins)
}

// shows says whether the filter picks the library of a change.
func (s *Service) shows(filter TrashFilter, library string) bool {
	return s.libraries[library] != nil && (filter.Library == nil || *filter.Library == library)
}

// pick fills in the bins and numbers of out and returns the rows the filter
// picks, without their lines.
func (s *Service) pick(out *TrashList, filter TrashFilter) ([]TrashRow, error) {
	heads, err := s.log.TrashHeads()
	if err != nil {
		return nil, err
	}
	bins := s.looked()
	for _, name := range out.Libraries {
		if !s.shows(filter, name) {
			continue
		}
		bin := bins[name].TrashBin
		bin.Library, bin.Dir = name, s.libraries[name].TrashDir()
		out.Bins = append(out.Bins, bin)
		out.Emptied = out.Emptied || bin.Empty || bin.Gone
		out.Counting = out.Counting || bin.At.IsZero()
	}

	undoing := openUndos(heads)
	puts, err := s.log.TrashRetired(unknown(heads, bins, undoing, func(library string) bool { return s.shows(filter, library) }))
	if err != nil {
		return nil, err
	}

	var rows []TrashRow
	for _, one := range heads {
		if !s.shows(filter, one.Library) {
			continue
		}
		row, shown := rowFor(one, undoing[one.ID], bins[one.Library], puts)
		if !shown {
			continue
		}
		out.Counting = out.Counting || row.Counted == CountWaiting
		out.Total++
		out.Reasons[row.Reason]++
		if filter.Reason == "" || filter.Reason == row.Reason {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// working says whether a job is, or was, at the files of a change: a count of
// them would not last.
func working(state model.ChangeState) bool {
	return state == model.StateRunning || state == model.StateReverting
}

// openUndos are the undos that are not over, by the change each takes back.
func openUndos(heads []model.Trashed) map[int64]int64 {
	out := map[int64]int64{}
	for _, one := range heads {
		if one.Undoes != 0 && one.State.Open() {
			out[one.Undoes] = one.ID
		}
	}
	return out
}

// unknown are the changes shown that no look tells of.
func unknown(heads []model.Trashed, bins map[string]seenBin, undoing map[int64]int64, shows func(string) bool) []int64 {
	var out []int64
	for _, one := range heads {
		_, known := bins[one.Library].of[one.ID]
		if shows(one.Library) && (!known || working(one.State) || undoing[one.ID] != 0) {
			out = append(out, one.ID)
		}
	}
	return out
}

// rowFor makes the row of a change, or none: it put nothing in the trash, or
// that was emptied by hand. undo is its open undo, or 0.
func rowFor(one model.Trashed, undo int64, bin seenBin, puts map[int64]bool) (TrashRow, bool) {
	// Its files are moving, or may yet.
	moving := working(one.State) || undo != 0
	seen, known := bin.of[one.ID]
	known = known && !moving
	if known && seen.emptied() {
		return TrashRow{}, false
	}
	if !known {
		retired, any := puts[one.ID]
		if !any {
			return TrashRow{}, false
		}
		seen.retired = retired
	}

	one.Retired = seen.retired
	row := TrashRow{Line: Line{Entry: Entry{Change: model.Change{ID: one.ID, State: one.State}}}, Reason: reasonOf(one), Put: seen.put, Undoing: model.Change{ID: undo}}
	switch {
	case bin.Wrong != "" || bin.Missing || known && seen.shut:
		row.Counted = CountFailed
	case moving:
		row.Counted = CountOpen
	case !known:
		row.Counted = CountWaiting
	default:
		row.Counted, row.Held = CountDone, seen.held
	}
	return row, true
}

// fill reads the lines of the rows of a page.
func (s *Service) fill(out *TrashList, rows []TrashRow) error {
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	lines, err := s.alone(ids)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].Line = lines[i]
		if rows[i].Partial() {
			rows[i].Action = ActionNone
		}
		if undo := rows[i].Undoing.ID; undo != 0 {
			if rows[i].Undoing, err = s.log.Get(undo); err != nil {
				return err
			}
		}
	}
	out.Rows = rows
	return nil
}

// askCounts queues a look unless one waits or runs.
func (s *Service) askCounts() error {
	if s.counts == nil || s.counts.Busy(askCount, "") {
		return nil
	}
	return s.counts.Add(jobs.Job{Kind: askCount, Run: s.count})
}

// count is the job behind askCounts. Each library is kept once it is done.
func (s *Service) count(ctx context.Context) error {
	now, err := s.asStored()
	if err != nil {
		return err
	}

	for _, name := range slices.Sorted(maps.Keys(s.libraries)) {
		bin, err := s.lookAt(ctx, name, now)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}

		s.seen.mu.Lock()
		if s.seen.bins == nil {
			s.seen.bins = map[string]seenBin{}
		}
		s.seen.bins[name] = bin
		s.seen.mu.Unlock()
	}
	return nil
}

// stored is what the database says before a walk.
type stored struct {
	undos          map[int64]int64 // see repos.Changes.Undos
	heads, changes []model.Trashed // of all libraries
}

// asStored is read before the disk is walked: a change that comes meanwhile
// waits for the next look instead of showing as emptied.
func (s *Service) asStored() (now stored, err error) {
	if now.undos, err = s.log.Undos(); err != nil {
		return now, err
	}
	if now.heads, err = s.log.TrashHeads(); err != nil {
		return now, err
	}
	now.changes, err = s.log.Trashed()
	return now, err
}

// atRest are the changes of a library no job is, or was, at: not itself, and
// not an undo of it, also one that came and went during the walk.
func (s *Service) atRest(library string, now stored) (map[int64]bool, error) {
	undos, err := s.log.Undos()
	if err != nil {
		return nil, err
	}
	open := openUndos(now.heads)

	out := map[int64]bool{}
	for _, one := range now.heads {
		if one.Library == library && !working(one.State) && open[one.ID] == 0 && undos[one.ID] == now.undos[one.ID] {
			out[one.ID] = true
		}
	}
	return out, nil
}

// lookAt walks the trash of a library.
func (s *Service) lookAt(ctx context.Context, library string, now stored) (seenBin, error) {
	before := s.looked()[library]
	files, shut, walked := s.libraries[library].Trash(ctx)
	disk := s.seen.disk(s.libraries[library])
	bare := len(files)+len(shut) == 0
	rest, err := s.atRest(library, now)
	if err != nil {
		return seenBin{}, err
	}

	// Changes that began during the walk may own what it found.
	later, err := s.log.Trashed()
	if err != nil {
		return seenBin{}, err
	}

	had := hadFiles(library, now, rest, before)
	gone := missed(had, files, bare, before.disk, disk) // before tally empties files
	found, owners, loose := tally(library, withLater(now.changes, later), files, shut)
	lost := gone && !returned(before.of, found, shut)
	out := seenBin{TrashBin: TrashBin{At: time.Now(), Loose: loose, Shut: shut}, of: map[int64]seenChange{}, had: owners, disk: before.disk}
	// A look that saw nothing says nothing of where the files are.
	if len(owners) > 0 || before.disk == 0 {
		out.disk = disk
	}
	for id := range rest {
		out.of[id] = found[id] // zero: it put nothing there
	}

	switch {
	case errors.Is(walked, change.ErrNoTrash):
		out.Missing = len(had) > 0
	case walked != nil:
		out.Wrong = walked.Error()
	case lost:
		out.Empty, out.Gone = bare, !bare
	}
	if lost || out.Missing || out.Wrong != "" {
		out.had, out.disk = had, before.disk
	}
	if out.Missing || out.Wrong != "" {
		out.of = before.of // nothing was seen
	}
	return out, nil
}

// hadFiles are the files that should be in the trash: those the last look
// knows of changes still at rest, else those of the changes it has not seen.
// What Kontor took out again, or is at, does not count.
func hadFiles(library string, now stored, rest map[int64]bool, before seenBin) map[string]int64 {
	out := map[string]int64{}
	for file, id := range before.had {
		if id == 0 || rest[id] {
			out[file] = id
		}
	}
	if len(out) > 0 {
		return out
	}

	for _, one := range now.changes {
		if _, seen := before.of[one.ID]; seen || one.Library != library || !rest[one.ID] {
			continue
		}
		for _, file := range one.Files {
			out[file] = one.ID
		}
	}
	return out
}

// missed says whether what was had is gone with its drive rather than emptied by
// hand: none of it is there, and the trash is on another device than it was.
// Where no look saw the device yet, or only loose files were had, only a trash
// with nothing at all counts: what lay in a mount point is no loss.
func missed(had, there map[string]int64, bare bool, was, is uint64) bool {
	if len(had) == 0 || anyOf(had, there) {
		return false
	}
	if was == 0 || onlyLoose(had) {
		return bare && (was == 0 || was != is)
	}
	return was != is
}

// onlyLoose says whether no file had is that of a change.
func onlyLoose(had map[string]int64) bool {
	for _, id := range had {
		if id != 0 {
			return false
		}
	}
	return true
}

// returned says whether files of a change are there that the last look found
// gone: then this is the drive they are on, whatever lay in its place before. A
// folder that cannot be read is on some drive too.
func returned(before map[int64]seenChange, found tallied, shut []string) bool {
	if len(shut) > 0 {
		return true
	}
	for id, was := range before {
		if was.put > 0 && was.emptied() && found[id].held.Files > 0 {
			return true
		}
	}
	return false
}

// withLater puts the changes that are new in later before the others, as the
// newest come first.
func withLater(changes, later []model.Trashed) []model.Trashed {
	known := map[int64]bool{}
	for _, one := range changes {
		known[one.ID] = true
	}
	fresh := slices.DeleteFunc(later, func(one model.Trashed) bool { return known[one.ID] })
	return append(fresh, changes...)
}

// anyOf says whether one of the files had is among those there.
func anyOf(had, there map[string]int64) bool {
	for file := range had {
		if _, found := there[file]; found {
			return true
		}
	}
	return false
}

// tallied is what a walk found, by change.
type tallied map[int64]seenChange

// below says whether a file lies in one of these folders.
func below(file string, folders []string) bool {
	return slices.ContainsFunc(folders, func(folder string) bool { return model.LiesBelow(file, folder) })
}

// tally gives each file found to the newest change of the library that put one
// there; what is left over is loose. owners are the files found, each with its
// change, 0 if loose. It empties files of what it gave.
func tally(library string, changes []model.Trashed, files map[string]int64, shut []string) (of tallied, owners map[string]int64, loose Held) {
	of, owners = tallied{}, map[string]int64{}
	for _, one := range changes {
		if one.Library != library {
			continue
		}
		seen := seenChange{put: len(one.Files), retired: one.Retired}
		for _, file := range one.Files {
			if bytes, there := files[file]; there {
				seen.held.add(bytes)
				owners[file] = one.ID
				delete(files, file)
				continue
			}
			seen.shut = seen.shut || below(file, shut)
		}
		of[one.ID] = seen
	}

	for file, bytes := range files {
		owners[file] = 0
		loose.add(bytes)
	}
	return of, owners, loose
}

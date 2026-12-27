package history

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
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
	TrashRetired  TrashReason = "retired" // an original of an audiobook
	TrashUndone   TrashReason = "undone"
	TrashOther    TrashReason = "other" // none of the above
)

// TrashReasons are all of them, as the filter lists them.
var TrashReasons = []TrashReason{TrashReplaced, TrashImported, TrashEdited, TrashText, TrashDeleted, TrashPicture, TrashRetired, TrashUndone, TrashOther}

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
}

// Open says whether the change is not over: its files must stay.
func (r TrashRow) Open() bool { return r.State.Open() }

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
	Emptied   bool   // a bin is Empty
	Counting  bool   // a number of the page is still to come
	Failed    string // why the last look failed, or ""
	ReadOnly  bool   // nothing can be put back now
}

// counted is what the last looks into the trashes saw, by library.
type counted struct {
	mu   sync.Mutex
	bins map[string]seenBin
}

// seenBin is one look. It is replaced by the next, never altered.
type seenBin struct {
	TrashBin // without Library and Dir
	of       map[int64]seenChange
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
func (s *Service) UseCounts(queue *jobs.Queue) { s.counts = queue }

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
		out.Emptied = out.Emptied || bin.Empty
		out.Counting = out.Counting || bin.At.IsZero()
	}

	puts, err := s.log.TrashRetired(unknown(heads, bins, func(library string) bool { return s.shows(filter, library) }))
	if err != nil {
		return nil, err
	}

	var rows []TrashRow
	for _, one := range heads {
		if !s.shows(filter, one.Library) {
			continue
		}
		row, shown := rowFor(one, bins[one.Library], puts)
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

// unknown are the changes shown that no look tells of.
func unknown(heads []model.Trashed, bins map[string]seenBin, shows func(string) bool) []int64 {
	var out []int64
	for _, one := range heads {
		if _, known := bins[one.Library].of[one.ID]; shows(one.Library) && (!known || working(one.State)) {
			out = append(out, one.ID)
		}
	}
	return out
}

// rowFor makes the row of a change, or none: it put nothing in the trash, or
// that was emptied by hand.
func rowFor(one model.Trashed, bin seenBin, puts map[int64]bool) (TrashRow, bool) {
	seen, known := bin.of[one.ID]
	known = known && !working(one.State)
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
	row := TrashRow{Line: Line{Entry: Entry{Change: model.Change{ID: one.ID, State: one.State}}}, Reason: reasonOf(one), Put: seen.put}
	switch {
	case bin.Wrong != "" || bin.Missing || known && seen.shut:
		row.Counted = CountFailed
	case working(one.State):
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
	// Read first: a change that comes while the disk is walked waits for the
	// next look instead of showing as emptied. So does one a job is at.
	heads, err := s.log.TrashHeads()
	if err != nil {
		return err
	}
	changes, err := s.log.Trashed()
	if err != nil {
		return err
	}

	for _, name := range slices.Sorted(maps.Keys(s.libraries)) {
		bin := s.lookAt(ctx, name, heads, changes)
		if ctx.Err() != nil {
			return ctx.Err()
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

// lookAt walks the trash of a library. heads and changes are those of all.
func (s *Service) lookAt(ctx context.Context, library string, heads, changes []model.Trashed) seenBin {
	before := s.looked()[library]
	files, shut, err := s.libraries[library].Trash(ctx)
	bare := len(files) == 0 && len(shut) == 0

	found, loose := tally(library, changes, files, shut)
	out := seenBin{TrashBin: TrashBin{At: time.Now(), Loose: loose, Shut: shut}, of: map[int64]seenChange{}}
	for _, one := range heads {
		if one.Library == library && !working(one.State) {
			out.of[one.ID] = found[one.ID] // zero: it put nothing there
		}
	}
	expected := before.Empty || hadFiles(out.of, found, before.of)

	switch {
	case errors.Is(err, change.ErrNoTrash):
		out.Missing = expected
	case err != nil:
		out.Wrong = err.Error()
	case bare:
		out.Empty = expected || before.Loose.Files > 0
	}
	if out.Missing || out.Wrong != "" {
		out.of = before.of // nothing was seen
	}
	return out
}

// hadFiles says whether a change at rest should have files in the trash: the
// last look saw some, or has not seen the change.
func hadFiles(now map[int64]seenChange, found tallied, before map[int64]seenChange) bool {
	for id := range now {
		was, seen := before[id]
		if found[id].put > 0 && (!seen || !was.emptied()) {
			return true
		}
	}
	return false
}

// tallied is what a walk found, by change.
type tallied map[int64]seenChange

// below says whether a file lies in one of these folders.
func below(file string, folders []string) bool {
	return slices.ContainsFunc(folders, func(folder string) bool { return strings.HasPrefix(file, folder+"/") })
}

// tally gives each file found to the newest change of the library that put one
// there; what is left over is loose. It empties files of what it gave.
func tally(library string, changes []model.Trashed, files map[string]int64, shut []string) (tallied, Held) {
	of := tallied{}
	for _, one := range changes {
		if one.Library != library {
			continue
		}
		seen := seenChange{put: len(one.Files), retired: one.Retired}
		for _, file := range one.Files {
			if bytes, there := files[file]; there {
				seen.held.add(bytes)
				delete(files, file)
				continue
			}
			seen.shut = seen.shut || below(file, shut)
		}
		of[one.ID] = seen
	}

	var loose Held
	for _, bytes := range files {
		loose.add(bytes)
	}
	return of, loose
}

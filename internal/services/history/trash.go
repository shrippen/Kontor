package history

import (
	"context"
	"maps"
	"slices"
	"sync"

	"kontor/internal/model"
	"kontor/internal/services/jobs"
)

// The trash as the history tells it. No page may wait for the disk, so a job
// looks what is still there and the page shows what it saw:
//
//	page ─► changes (database) + last count (memory) ─► rows
//	  └──► askCount ─► walk each trash ─► per change: files, bytes; the rest: loose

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
	TrashMoved    TrashReason = "moved"
)

// TrashReasons are all of them, as the filter lists them.
var TrashReasons = []TrashReason{TrashReplaced, TrashImported, TrashEdited, TrashText, TrashDeleted, TrashPicture, TrashRetired, TrashUndone, TrashMoved}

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
	return TrashMoved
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
	CountFailed  Counted = "failed"  // the trash could not be read
)

// TrashRow is one change whose files lie in the trash.
type TrashRow struct {
	Line
	Reason  TrashReason
	Counted Counted
	Held    Held // of CountDone
}

// TrashBin is the trash of one library.
type TrashBin struct {
	Library string
	Dir     string
	Loose   Held   // files no change tells of
	Wrong   string // why it could not be read, or ""
}

// TrashFilter picks rows; nil and "" pick all.
type TrashFilter struct {
	Library *string // of the music if ""
	Reason  TrashReason
}

// TrashList is what the page of the trash shows.
type TrashList struct {
	Rows      []TrashRow // of the page asked for
	More      bool       // older rows follow
	Bins      []TrashBin // those the filter picks, the music first
	Libraries []string   // all, the music first
	Reasons   map[TrashReason]int
	Total     int    // rows of the library picked, whatever the reason
	Counting  bool   // a number of the page is still to come
	Failed    string // why the last look failed, or ""
	ReadOnly  bool   // nothing can be put back now
}

// counted is what the last look into the trashes saw.
type counted struct {
	mu    sync.Mutex
	done  bool
	of    map[int64]Held // by change
	loose map[string]Held
	wrong map[string]string // by library
}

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
	changes, err := s.log.Trashed()
	if err != nil {
		return out, err
	}

	picked, waiting := s.pick(&out, changes, filter)
	out.Counting = waiting

	from := min((page-1)*pageSize, len(picked))
	to := min(from+pageSize, len(picked))
	out.More = to < len(picked)
	return out, s.fill(&out, picked[from:to])
}

// pick fills in the bins and numbers of out and returns the rows the filter
// picks, without their lines, and whether any waits to be counted.
func (s *Service) pick(out *TrashList, changes []model.Trashed, filter TrashFilter) (rows []TrashRow, waiting bool) {
	s.seen.mu.Lock()
	defer s.seen.mu.Unlock()

	for _, name := range out.Libraries {
		if filter.Library == nil || *filter.Library == name {
			out.Bins = append(out.Bins, TrashBin{Library: name, Dir: s.libraries[name].TrashDir(), Loose: s.seen.loose[name], Wrong: s.seen.wrong[name]})
		}
	}
	waiting = !s.seen.done

	for _, one := range changes {
		shown := one.State == model.StateApplied && s.libraries[one.Library] != nil && (filter.Library == nil || *filter.Library == one.Library)
		if !shown {
			continue
		}
		row := TrashRow{Line: Line{Entry: Entry{Change: model.Change{ID: one.ID}}}, Reason: reasonOf(one)}
		held, known := s.seen.of[one.ID]
		switch {
		case s.seen.wrong[one.Library] != "":
			row.Counted = CountFailed
		case !known:
			row.Counted, waiting = CountWaiting, true
		case held.Files == 0:
			continue // emptied by hand
		default:
			row.Counted, row.Held = CountDone, held
		}

		out.Total++
		out.Reasons[row.Reason]++
		if filter.Reason == "" || filter.Reason == row.Reason {
			rows = append(rows, row)
		}
	}
	return rows, waiting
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

// count is the job behind askCounts.
func (s *Service) count(ctx context.Context) error {
	// Read first: a change that comes while the disk is walked waits for the
	// next look instead of showing as emptied.
	changes, err := s.log.Trashed()
	if err != nil {
		return err
	}

	files, wrong := map[string]map[string]int64{}, map[string]string{}
	for name, library := range s.libraries {
		if files[name], err = library.Trash(ctx); err != nil {
			wrong[name] = err.Error()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	of, loose := tally(changes, files)

	s.seen.mu.Lock()
	defer s.seen.mu.Unlock()
	s.seen.done, s.seen.of, s.seen.loose, s.seen.wrong = true, of, loose, wrong
	return nil
}

// tally gives each file found to the newest change that put one there; what is
// left over is loose. It empties files of what it gave.
func tally(changes []model.Trashed, files map[string]map[string]int64) (map[int64]Held, map[string]Held) {
	of := map[int64]Held{}
	for _, one := range changes {
		var held Held
		for _, file := range one.Files {
			if bytes, there := files[one.Library][file]; there {
				held.add(bytes)
				delete(files[one.Library], file)
			}
		}
		of[one.ID] = held
	}

	loose := map[string]Held{}
	for library, left := range files {
		var held Held
		for _, bytes := range left {
			held.add(bytes)
		}
		loose[library] = held
	}
	return of, loose
}

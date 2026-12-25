package inbox

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"kontor/internal/model"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
)

// Block is why a sure album in auto is not imported by itself; "" is nothing.
type Block string

const (
	// BlockShut: folders of the library cannot be read (see importSure).
	BlockShut Block = "shut"
	// BlockRefused: the library cannot be written (see Refused).
	BlockRefused Block = "refused"
	// BlockHeld: a preview that cannot be stored while Refused or Stalled.
	BlockHeld Block = "held"
	// BlockUnchecked: a preview of a library nobody looked at since the start.
	BlockUnchecked Block = "unchecked"
	// BlockLane: lanes of the inbox cannot be read (see Shut). No album says so.
	BlockLane Block = "lane"
)

// stall is why the last pass could not look through the inbox.
type stall struct {
	why    string
	unread bool // the inbox could not be read: reading it again tells
}

// inboxError is a failure to read the inbox, not one of what is kept about it.
type inboxError struct{ error }

// unreadable marks err, if any, as a failure to read the inbox.
func unreadable(err error) error {
	if err == nil {
		return nil
	}
	return &inboxError{err}
}

// refusal is why the library could not be written the last time.
type refusal struct {
	why   string
	empty bool // it is empty and was not adopted yet
}

// Refused says why the library cannot be written, "" if it could the last time.
// empty: the owner has to confirm that the empty library is meant.
func (s *Service) Refused() (why string, empty bool) {
	if last := s.refused.Load(); last != nil {
		return last.why, last.empty
	}
	return "", false
}

// writable is changes.Writable, kept for the page: else only the log has it.
// Whatever it fails with is about the library as a whole, not about one album.
func (s *Service) writable() error { return s.note(s.changes.Writable()) }

// note keeps what the library answered.
func (s *Service) note(err error) error {
	if err != nil {
		s.refuse(err)
		return err
	}
	s.refused.Store(nil)
	s.checked.Store(true)
	return nil
}

func (s *Service) refuse(err error) {
	s.refused.Store(&refusal{why: err.Error(), empty: errors.Is(err, change.ErrNewLibrary)})
}

// recheck asks again whether the library can be written, where the page says so:
// of a refusal that may be over, or a preview it shows as ready. It waits for no
// other writer, which may scan for an hour: what was known stays then.
func (s *Service) recheck() {
	if s.refused.Load() == nil && !s.previewed() {
		return
	}
	if err := s.changes.TryWritable(); !errors.Is(err, change.ErrBusy) {
		_ = s.note(err) // kept for the page
	}
}

// AskRecheck queues a new look at what the page says keeps Kontor from storing:
// the owner may have removed it, and the next pass is up to ten minutes away. The
// queue does the looking, not the page.
func (s *Service) AskRecheck() {
	why, _ := s.Refused()
	nothing := why == "" && !s.unread() && (s.checked.Load() || !s.previewed())
	if !s.Writes() || nothing || s.queue.Busy(askRecheck, "") {
		return
	}
	run := func(ctx context.Context) error {
		if s.unread() {
			_, _, err := s.seeing(ctx)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.stall(unreadable(err))
		}
		if why, _ := s.Refused(); why != "" || !s.checked.Load() {
			s.recheck()
		}
		return nil
	}
	// A full queue: the next page asks again.
	_ = s.queue.Add(jobs.Job{Kind: askRecheck, Run: run})
}

// previewed says whether any folder has a preview.
func (s *Service) previewed() bool {
	folders, err := s.matches.Folders() // what was found there is not needed
	if err != nil {
		return false
	}
	_, previews, err := s.changes.Previews(folders)
	return err == nil && len(previews) > 0
}

// Stalled says why the last pass could not look through the inbox, or "": nothing
// is searched or imported then.
func (s *Service) Stalled() string {
	if last := s.stalled.Load(); last != nil {
		return last.why
	}
	return ""
}

// unread says whether the inbox itself could not be read.
func (s *Service) unread() bool {
	last := s.stalled.Load()
	return last != nil && last.unread
}

func (s *Service) stall(err error) {
	if err == nil {
		s.stalled.Store(nil)
		return
	}
	s.stalled.Store(&stall{why: err.Error(), unread: errors.As(err, new(*inboxError))})
}

// atWork is what a job or the running pass does with a folder.
type atWork struct{ computing, searching, queued, importing bool }

func (s *Service) work(folder string) atWork {
	stores := []jobs.Kind{askStore, askMove, askTrash, askSplit}
	return atWork{
		computing: s.computing(folder),
		searching: s.queue.Busy(askSearch, folder),
		queued:    s.orders.holds(folder) || slices.ContainsFunc(stores, func(kind jobs.Kind) bool { return s.queue.Busy(kind, folder) }),
		importing: s.imported() == folder,
	}
}

func (a atWork) or(b atWork) atWork {
	return atWork{a.computing || b.computing, a.searching || b.searching, a.queued || b.queued, a.importing || b.importing}
}

// atWorkIn is work for many folders. A page reads it before the states, and work
// after them: a job that begins or ends in between is seen all the same, else a
// healthy import would look hung.
func (s *Service) atWorkIn(folders []string) map[string]atWork {
	out := make(map[string]atWork, len(folders))
	for _, folder := range folders {
		out[folder] = s.work(folder)
	}
	return out
}

// block is what keeps a pass from importing what is sure in auto.
func (s *Service) block() (Block, error) {
	shut, err := s.albums.Shut()
	switch {
	case err != nil:
		return "", err
	case len(shut.Told()) > 0:
		return BlockShut, nil
	case s.refused.Load() != nil:
		return BlockRefused, nil
	}
	return "", nil
}

// holdup is why no preview can be stored now, or "".
func (s *Service) holdup() Block {
	why, _ := s.Refused()
	switch {
	case why != "" || s.Stalled() != "":
		return BlockHeld
	case !s.checked.Load():
		return BlockUnchecked
	}
	return ""
}

// Halt says why no album is imported by itself just now, as block and holdup have
// it for each, with what was said then; "" if nothing does, or what passes by
// itself. No folder is touched.
func (s *Service) Halt() (Block, string, error) {
	block, err := s.block()
	if err != nil || block == BlockShut {
		return block, "", err
	}
	if why, _ := s.Refused(); why != "" {
		return BlockRefused, why, nil
	}
	if why := s.Stalled(); why != "" {
		return BlockHeld, why, nil
	}
	if lanes := s.Shut(); len(lanes) > 0 {
		return BlockLane, strings.Join(lanes, ", "), nil
	}
	return block, "", nil // unchecked passes
}

// barred says whether the lane of a folder may not be looked into.
func (s *Service) barred(folder string) bool { return s.Shut().Set().Holds(folder) }

// imported is the folder a pass imports just now, or "".
func (s *Service) imported() string {
	if folder := s.importing.Load(); folder != nil {
		return *folder
	}
	return ""
}

// onward says whether Kontor gets on with a folder that has no job, by itself and
// with nothing to choose, split or repair: it imports it, searches it for the
// first time, or searches it again before that turns weekly (the last of Again).
// In doubt it does not: the folder is the owner's.
func (s *Service) onward(r Result) bool {
	unsure := len(r.Candidates) > 0 && !r.Sure
	if !askable(r.Import) || r.Problem != "" || unsure || mixed(r.Found) || len(r.Damaged) > 0 || r.Bootleg || s.barred(r.Folder) || s.Stalled() != "" {
		return false
	}
	if r.Auto || r.Tries == unsearched {
		return true
	}
	// A sound nobody answered for is asked again without end.
	return r.Tries < len(s.rules.Again) && !s.unheard(r.Found) && !s.next(r.Found).IsZero()
}

// Stage says whose turn the folder is; the inbox page and the start page go by it.
func (r Result) Stage() model.Stage {
	switch {
	case r.Computing || r.Searching || r.Queued || r.Importing:
		return model.StageWorking
	case r.Askable && r.Seen() != 0 && r.Blocked != BlockHeld && r.Blocked != BlockUnchecked:
		return model.StageReady
	case r.onward:
		return model.StageWorking
	}
	return model.StageYours
}

// Unsure names what Waiting hangs on that is not in the database.
func (s *Service) Unsure() string {
	why, _ := s.Refused()
	return fmt.Sprint(s.queue.Changes(), s.Shut(), s.imported(), why, s.Stalled(), s.checked.Load())
}

package inbox

import (
	"errors"
	"fmt"

	"kontor/internal/model"
	"kontor/internal/services/change"
)

// Block is why a sure album in auto is not imported by itself; "" is nothing.
type Block string

const (
	// BlockShut: folders of the library cannot be read (see importSure).
	BlockShut Block = "shut"
	// BlockRefused: the library cannot be written (see Refused).
	BlockRefused Block = "refused"
)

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
func (s *Service) writable() error {
	err := s.changes.Writable()
	switch {
	case err == nil:
		s.refused.Store(nil)
	case change.Unwritable(err):
		s.refused.Store(&refusal{why: err.Error(), empty: errors.Is(err, change.ErrNewLibrary)})
	}
	return err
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
	if !askable(r.Import) || r.Problem != "" || unsure || mixed(r.Found) || len(r.Damaged) > 0 || r.Bootleg || s.barred(r.Folder) {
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
	case r.Askable && r.Seen() != 0:
		return model.StageReady
	case r.onward:
		return model.StageWorking
	}
	return model.StageYours
}

// Unsure names what Waiting hangs on that is not in the database.
func (s *Service) Unsure() string {
	why, _ := s.Refused()
	return fmt.Sprint(s.queue.Changes(), s.Shut(), s.imported(), why)
}

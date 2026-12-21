package inbox

import (
	"errors"
	"slices"
)

// skips says whether an ask for one folder of many is left out instead of
// failing the rest.
func skips(err error) bool {
	for _, e := range []error{ErrNoFolder, ErrNoRelease, ErrNoPlan, ErrFull} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// AskPreviews queues the preview of each folder as its best release (from
// bootleg: as it is), as the button of one folder does. A folder that
// cannot be asked, or finds the queue full, is skipped and counted.
func (s *Service) AskPreviews(folders []string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	for _, folder := range distinct(folders) {
		err := s.askBest(folder)
		if skips(err) {
			skipped++
			continue
		}
		if err != nil {
			return taken, skipped, err
		}
		taken++
	}
	return taken, skipped, nil
}

// askBest queues the preview of a folder as the search's best release.
func (s *Service) askBest(folder string) error {
	f, err := s.known(folder)
	if err != nil {
		return err
	}
	tried, _, err := s.changes.Tried(folder)
	if err != nil {
		return err
	}
	if tried != 0 {
		return ErrNoPlan
	}
	if isBootleg(folder) || len(f.Candidates) == 0 {
		return s.AskPreview(folder, "")
	}
	return s.AskPreview(folder, f.Candidates[0].ReleaseID)
}

// AskStores queues the import of each folder's newest preview, as the
// button of one folder does. A folder with no valid preview (none, stale,
// still computing, imported) is skipped and counted, as one that finds
// the queue full.
func (s *Service) AskStores(folders []string) (taken, skipped int, err error) {
	if !s.Writes() {
		return 0, 0, ErrReadOnly
	}
	for _, folder := range distinct(folders) {
		err := s.askPlanned(folder)
		if skips(err) {
			skipped++
			continue
		}
		if err != nil {
			return taken, skipped, err
		}
		taken++
	}
	return taken, skipped, nil
}

// askPlanned queues the import of the folder's newest preview.
func (s *Service) askPlanned(folder string) error {
	if s.computing(folder) {
		return ErrNoPlan
	}
	planned, err := s.changes.Planned(folder)
	if err != nil {
		return err
	}
	return s.AskStore(folder, planned.ID)
}

// distinct is the folders in order, each once.
func distinct(folders []string) []string {
	out := make([]string, 0, len(folders))
	for _, f := range folders {
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}
